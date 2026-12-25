# secret-mcp-tools Specification

## Purpose

The secret-mcp-tools capability gives agents MCP tools to ask the user for a secret, run a local command that uses it, and inspect or revoke stored secrets, while guaranteeing that no tool result ever contains the secret value. It exists so an agent can do work that needs a password or token without seeing it.

## Requirements

### Requirement: Request a secret without blocking

The MCP server SHALL provide a tool `request_secret` that accepts a required `session_id` (the session whose chat shows the prompt), a required `secret_id`, and optional `description` and `default_ttl_seconds`. It SHALL return within a bounded time and SHALL NOT wait for the user. The result SHALL be a status object whose `status` is one of `stored`, `pending`, `cancelled`, or `expired`, and SHALL never contain the secret value.

#### Scenario: Secret already stored

- **GIVEN** a valid stored secret with id `sudo-main`
- **WHEN** an agent calls `request_secret` with `secret_id` `sudo-main`
- **THEN** the result SHALL have `status` `stored` with the remaining seconds and SHALL NOT create a prompt

#### Scenario: First request creates a prompt

- **WHEN** an agent calls `request_secret` for an id that has no valid secret and no pending prompt
- **THEN** the result SHALL have `status` `pending` with a `prompt_id`, and exactly one input card SHALL be shown in the chat of `session_id`

#### Scenario: Polling does not create a second card

- **GIVEN** a pending prompt for `secret_id` `api-token`
- **WHEN** the agent calls `request_secret` for `api-token` again before the user answers
- **THEN** the result SHALL have `status` `pending` with the same `prompt_id` and no additional card SHALL be shown

#### Scenario: Terminal outcome is reported once

- **GIVEN** a prompt that the user cancelled
- **WHEN** the agent calls `request_secret` for the same id
- **THEN** the first call SHALL return `status` `cancelled`, and a following call SHALL create a new prompt

#### Scenario: Unknown session

- **WHEN** `request_secret` is called with a `session_id` that does not exist
- **THEN** the tool SHALL return an error that names the problem and SHALL NOT create a prompt


<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->

---
### Requirement: Run a local command with a secret

The MCP server SHALL provide a tool `run_with_secret` that accepts `session_id`, `secret_id`, `executable`, an `args` array, exactly one injection mode (`env_var` naming an environment variable, or `stdin` set to true), and optional `workdir`, `timeout_seconds`, and `approval_id`. The command SHALL be started directly without a shell, the secret SHALL be passed only through the chosen injection mode, and the secret SHALL NOT appear in the command line. `workdir` SHALL default to the working directory of `session_id`.

#### Scenario: Inject through an environment variable

- **GIVEN** a stored secret `token-1`
- **WHEN** an agent runs `curl` with `env_var` `API_TOKEN`
- **THEN** the process SHALL receive `API_TOKEN` with the secret value, and the result SHALL contain `exit_code`, redacted `stdout`, and redacted `stderr`

#### Scenario: Inject through stdin

- **GIVEN** a stored secret `sudo-main`
- **WHEN** an agent runs `sudo` with `args` `["-S", "ls"]` and `stdin` true
- **THEN** the process SHALL receive the secret on standard input followed by a newline

#### Scenario: Invalid injection mode

- **WHEN** a call sets both `env_var` and `stdin`, or neither
- **THEN** the tool SHALL return an error and SHALL NOT start a process

#### Scenario: Secret is not available

- **WHEN** a call names a `secret_id` that is not stored or has expired
- **THEN** the tool SHALL return `status` `secret_required` telling the agent to call `request_secret`, and SHALL NOT start a process

#### Scenario: No shell interpretation

- **WHEN** `args` contains `"; rm -rf ~"`
- **THEN** that text SHALL be passed to the executable as one literal argument and SHALL NOT be interpreted by any shell


<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->

---
### Requirement: Output is redacted

Before returning, the tool SHALL redact the injected secret and every other currently stored secret from `stdout`, `stderr`, and error text. Output SHALL be bounded in size; when output is cut, the result SHALL set `truncated` to true, and the cut SHALL NOT leave a partial prefix of any secret at the end of the returned text.

#### Scenario: Command prints the secret

- **GIVEN** a stored secret `hunter2`
- **WHEN** the command prints `password is hunter2`
- **THEN** the returned `stdout` SHALL be `password is [REDACTED]`

#### Scenario: Truncation at a secret boundary

- **GIVEN** a stored secret `hunter2` and output that is cut after `hunt`
- **WHEN** the result is returned
- **THEN** the returned text SHALL NOT end with a prefix of `hunter2` and `truncated` SHALL be true


<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->

---
### Requirement: Interpreters need user approval

A launcher that runs an interpreter, such as `sudo bash` or `env python`, SHALL require approval as well. When the executable's base name, ignoring case and a trailing `.exe`, is in a fixed set of interpreters and shells, `run_with_secret` SHALL NOT start the process until the user approves the exact command in the approval card. The first call SHALL return `status` `approval_pending` with an `approval_id` and show the card. After the user approves, a call that repeats the same command and passes that `approval_id` SHALL run once. A denied or expired approval SHALL return `status` `denied`.

#### Scenario: Interpreter first call

- **WHEN** an agent calls `run_with_secret` with executable `python`
- **THEN** the result SHALL have `status` `approval_pending` with an `approval_id`, an approval card SHALL be shown, and no process SHALL start

#### Scenario: Approved command runs once

- **GIVEN** an approved `approval_id` for command C
- **WHEN** the agent repeats C with that `approval_id`
- **THEN** the process SHALL run, and a further call with the same `approval_id` SHALL return `approval_pending` with a new approval

#### Scenario: Changed command does not reuse approval

- **GIVEN** an approved `approval_id` for command C
- **WHEN** the agent passes that `approval_id` with different `args`
- **THEN** the tool SHALL NOT run it and SHALL require a new approval

#### Scenario: Non-interpreter needs no approval

- **WHEN** an agent runs an executable that is not in the interpreter set
- **THEN** the process SHALL start without an approval card


<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->

---
### Requirement: Execution limits

`run_with_secret` SHALL apply a timeout (the given `timeout_seconds`, capped at a maximum, with a default when absent). On timeout it SHALL terminate the process and its child processes and return `status` `timed_out` with the redacted partial output. Starting the process SHALL count as one use of the secret. An executable that cannot be found MUST be rejected before any use or approval is consumed.

#### Scenario: Timeout

- **WHEN** the command runs longer than `timeout_seconds`
- **THEN** the process tree SHALL be terminated and the result SHALL have `status` `timed_out`

#### Scenario: Single-use secret is consumed by a run

- **GIVEN** a secret stored with `max_uses` of 1
- **WHEN** `run_with_secret` starts a process with it
- **THEN** the secret SHALL no longer be stored after the process starts

#### Scenario: Missing executable keeps a single-use secret

- **GIVEN** a secret stored with `max_uses` of 1
- **WHEN** `run_with_secret` names an executable that cannot be found
- **THEN** the call SHALL fail and the secret SHALL remain stored and unused


<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->

---
### Requirement: List and revoke tools

The MCP server SHALL provide `list_secrets` returning the metadata of all valid secrets, `revoke_secret` taking a `secret_id`, and `revoke_all_secrets`. None of them SHALL return a secret value. Revoking an unknown id SHALL return a not-found error.

#### Scenario: Revoke unknown id

- **WHEN** an agent calls `revoke_secret` with an id that is not stored
- **THEN** the tool SHALL return a not-found error

#### Scenario: Revoke all reports the count

- **GIVEN** two stored secrets
- **WHEN** an agent calls `revoke_all_secrets`
- **THEN** the result SHALL report 2 revoked and `list_secrets` SHALL return an empty list


<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->

---
### Requirement: No tool result contains a secret value

For every tool in this capability, no result, error message, or log line SHALL contain a secret value, including when arguments are invalid, a process fails to start, or the secret has expired.

#### Scenario: Process fails to start

- **WHEN** `run_with_secret` is called with an executable that does not exist
- **THEN** the error SHALL describe the failure and SHALL NOT contain the secret value or the environment


<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->

---
### Requirement: Secrets are server-wide, not per session

Secrets SHALL be identified by `secret_id` across the whole server. Any caller authenticated to the MCP endpoint SHALL be able to use or revoke a secret by its id regardless of which session requested it, because the caller's session identity is self-reported. The input card SHALL show the requesting session so the user can recognize who asks.

#### Scenario: Another session uses the secret

- **GIVEN** a secret stored through a prompt requested for session A
- **WHEN** an agent calls `run_with_secret` with `session_id` B and the same `secret_id`
- **THEN** the call SHALL be allowed to use the secret, and the documentation SHALL state that secrets are not isolated per session

<!-- @trace
source: temporary-secret-transfer
updated: 2026-12-25
code:
  - CHANGELOG.md
  - cmd/desktop/desktop_windows_amd64.syso
  - internal/mcp/secret_tools.go
tests:
  - internal/mcp/secret_tools_test.go
  - docs/spec/secret-transfer.md
-->