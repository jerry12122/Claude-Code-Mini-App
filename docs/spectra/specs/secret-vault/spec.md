# secret-vault Specification

## Purpose

The secret-vault capability keeps user-provided secrets (passwords, tokens) in process memory only, with a mandatory lifetime, so that an agent can use a secret without the secret ever being persisted or shown. It also provides output redaction so a secret that a command prints is never returned to the agent.

## Requirements

### Requirement: Secrets exist only in memory

The vault SHALL hold secret values only in process memory. The system SHALL NOT write a secret value to the database, a configuration file, a log, or any other persistent store, and SHALL NOT provide any code path that keeps a secret across a server restart.

#### Scenario: Server restart discards every secret

- **WHEN** the server process restarts while the vault holds stored secrets
- **THEN** the vault SHALL be empty after the restart and every previous secret id SHALL be reported as not found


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
### Requirement: Lifetime is mandatory

Storing a secret SHALL require a positive integer `ttl_seconds`. The vault SHALL reject a store request whose `ttl_seconds` is missing, zero, negative, or not an integer, and SHALL NOT apply a default that never expires.

#### Scenario: Store without a valid lifetime is rejected

- **WHEN** a store request has `ttl_seconds` of 0, -5, or no value
- **THEN** the vault SHALL reject the request and SHALL NOT store anything

##### Example: lifetime validation

| ttl_seconds | Result |
| ----------- | ------ |
| 300 | stored |
| 1 | stored |
| 0 | rejected |
| -5 | rejected |
| (absent) | rejected |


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
### Requirement: Expired secrets are wiped and unusable

When a secret's lifetime ends, the vault SHALL zero its stored bytes and remove it, without waiting for a later access. An expired secret SHALL NOT be returned by any read, use, or list operation, even if the cleanup has not yet run.

#### Scenario: Secret is unusable after its lifetime

- **GIVEN** a secret stored with `ttl_seconds` of 60
- **WHEN** 61 seconds have elapsed and a caller tries to use it
- **THEN** the use SHALL fail as not found and the secret SHALL NOT appear in the secret list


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
### Requirement: Single-use secrets

A secret stored with `max_uses` of 1 SHALL be wiped and removed immediately after its first use. A secret without `max_uses` SHALL stay usable until its lifetime ends or it is revoked.

#### Scenario: Second use of a single-use secret fails

- **GIVEN** a secret stored with `max_uses` of 1
- **WHEN** it is used twice in a row
- **THEN** the first use SHALL succeed and the second SHALL fail as not found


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
### Requirement: Revocation wipes immediately

The vault SHALL support revoking one secret by id and revoking all secrets. Revocation SHALL zero the stored bytes and remove the entries immediately.

#### Scenario: Revoke all

- **GIVEN** three stored secrets
- **WHEN** all secrets are revoked
- **THEN** the secret list SHALL be empty and the revoke result SHALL report 3 removed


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
### Requirement: Metadata never contains the value

Every read-only view of a secret (list, status, error text) SHALL expose only its id, description, `ttl_seconds`, remaining seconds, use count, and `max_uses`. No view SHALL contain the secret value, a hash of it, a prefix, or its length.

#### Scenario: List output

- **GIVEN** a stored secret whose value is `hunter2`
- **WHEN** the secret list is requested
- **THEN** the result SHALL contain the id, description, remaining seconds, use count, and `max_uses`, and SHALL NOT contain `hunter2`, its hash, or its length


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
### Requirement: Output redaction

The vault SHALL provide a redaction function that replaces every occurrence of the given secret values in a text with `[REDACTED]`. When one secret value contains another, the longer value SHALL be replaced first so no fragment of the longer value remains.

#### Scenario: Overlapping secrets

- **GIVEN** secrets `pass` and `password123`
- **WHEN** the text `login password123 or pass` is redacted with both
- **THEN** the result SHALL be `login [REDACTED] or [REDACTED]`

#### Scenario: Secret absent from text

- **WHEN** a text that contains none of the given secrets is redacted
- **THEN** the text SHALL be returned unchanged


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
### Requirement: Memory protection is best effort

On platforms that support it, the vault SHALL try to keep secret bytes out of swap and encrypted while resident, and SHALL zero them when wiped. When the platform does not support these protections or a protection call fails, the vault SHALL still store the secret in a zeroable byte buffer and SHALL NOT fail the store request.

#### Scenario: Protection call fails

- **WHEN** locking or encrypting the memory fails on the current platform
- **THEN** the secret SHALL still be stored and usable, and it SHALL still be zeroed when wiped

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