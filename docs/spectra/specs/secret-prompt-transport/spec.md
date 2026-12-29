# secret-prompt-transport Specification

## Purpose

The secret-prompt-transport capability lets the user hand a secret to the server through a chat card, encrypted with a one-time key, without the secret entering chat history, the database, or logs. It also defines a full mode for secure contexts and a clearly labelled degraded mode for plain HTTP.

## Requirements

### Requirement: Secret input card

When an agent requests a secret, the owner's chat view for the requesting session SHALL show an input card containing the secret description, a password field with a show/hide toggle, lifetime choices, a single-use option, a submit action, and a cancel action. The card SHALL also show which session requested the secret, using the session id as reported by the requesting agent.

#### Scenario: Card appears for a pending request

- **WHEN** an agent requests a secret for session S and no valid secret with that id exists
- **THEN** the owner's chat view for S SHALL show the input card with status pending

#### Scenario: Submit with chosen lifetime

- **GIVEN** the input card is pending
- **WHEN** the user enters a value, chooses a 5 minute lifetime, and submits
- **THEN** the secret SHALL be stored with `ttl_seconds` of 300 and the card SHALL close

#### Scenario: Cancel

- **WHEN** the user cancels the card
- **THEN** no secret SHALL be stored and the request status SHALL become cancelled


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
### Requirement: Prompt lifetime and reconnection

A pending prompt SHALL expire after a fixed timeout and then report status expired. A pending prompt SHALL be shown again when the owner's client reconnects or loads the session while it is still pending. Prompts SHALL exist only in memory and SHALL be lost on server restart.

#### Scenario: Prompt expires

- **GIVEN** a prompt that nobody answers
- **WHEN** the prompt timeout elapses
- **THEN** its status SHALL become expired and a later submit for it SHALL be rejected

#### Scenario: Client reconnects while pending

- **GIVEN** a pending prompt and an owner client that disconnects
- **WHEN** the client reconnects to the session before the prompt expires
- **THEN** the pending card SHALL be shown again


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
### Requirement: One-time key encryption

For every prompt the server SHALL generate a new X25519 key pair, keep the private key only in memory, and send only the public key to the client. The client SHALL encrypt the secret with that public key before sending it, and the plaintext SHALL NOT be sent over the WebSocket or HTTP. The server SHALL accept at most one submission per prompt and SHALL discard the private key after the submission is accepted, cancelled, or expired.

#### Scenario: Plaintext is never transmitted

- **WHEN** the user submits a secret value `hunter2`
- **THEN** the message sent to the server SHALL contain only the prompt id, the client public key, the nonce, and the ciphertext, and SHALL NOT contain `hunter2`

#### Scenario: Second submission is rejected

- **GIVEN** a prompt whose submission was already accepted
- **WHEN** another submission arrives for the same prompt id
- **THEN** the server SHALL reject it and SHALL NOT change the stored secret

#### Scenario: Tampered ciphertext

- **WHEN** a submission arrives with ciphertext that does not decrypt for that prompt
- **THEN** the server SHALL reject it, SHALL NOT store anything, and SHALL leave the prompt pending

#### Scenario: Unknown prompt id

- **WHEN** a submission names a prompt id that does not exist or has expired
- **THEN** the server SHALL reject it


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
### Requirement: Full mode and degraded mode

The client SHALL decide the mode from whether the page is a secure context. In a secure context (HTTPS or localhost) the card SHALL show full mode. In a non-secure context (plain HTTP) the card SHALL show degraded mode, SHALL state that active attacks are not prevented because the public key and the page script are not authenticated, and SHALL keep the submit action disabled until the user explicitly confirms. Encryption SHALL be used in both modes and SHALL NOT depend on `crypto.subtle`.

#### Scenario: Secure context

- **WHEN** the card is shown on an HTTPS page or on localhost
- **THEN** the card SHALL indicate full mode and the submit action SHALL be available without an extra confirmation

#### Scenario: Plain HTTP

- **WHEN** the card is shown on a plain HTTP page that is not localhost
- **THEN** the card SHALL indicate degraded mode with the active-attack warning, and the submit action SHALL stay disabled until the user confirms the warning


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
### Requirement: Secret never enters history, queue, or logs

Handling a secret submission SHALL NOT create or modify rows in the messages table or the queued messages table, SHALL NOT write the secret, the ciphertext, or the decrypted value to any log, and SHALL NOT include them in any broadcast to other connections. Secret prompts and submissions SHALL use WebSocket message types that are separate from chat input.

#### Scenario: Database unchanged

- **GIVEN** the row counts of the messages and queued messages tables
- **WHEN** a secret prompt is created and a secret is submitted
- **THEN** both row counts SHALL be unchanged

#### Scenario: Logs contain no secret

- **WHEN** a secret `hunter2` is submitted and the server logs are collected
- **THEN** the logs SHALL NOT contain `hunter2` or the ciphertext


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
### Requirement: Owner-only prompts

Secret prompts and submissions SHALL be available only to the owner's authenticated connection. Share-link guests and read-only viewers SHALL NOT receive prompt messages and SHALL NOT be able to submit or cancel a prompt.

#### Scenario: Guest connection

- **GIVEN** a pending prompt for a session that also has a share-link guest connected
- **WHEN** the prompt is broadcast
- **THEN** the guest connection SHALL NOT receive it, and a guest submission SHALL be rejected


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
### Requirement: Command approval card

When a tool call needs the user's approval to run a command, the owner's chat view SHALL show an approval card with the full executable and arguments, the way the secret will be injected, and approve and deny actions. When the command's purpose can be remembered, the card SHALL also state what that purpose covers and offer an action that approves it for later runs, as defined by the `secret-mcp-tools` capability. The card SHALL show the independent review's explanation of what the command does and why the user is asked; without one, it SHALL show the agent's own description, when given, marked as written by the AI. A one-time approval SHALL apply to exactly the command shown and SHALL be consumed by one execution. An unanswered approval SHALL expire after a fixed timeout and count as denied.

#### Scenario: Approve once

- **GIVEN** a pending approval for command C
- **WHEN** the user approves it
- **THEN** exactly one execution of C SHALL be allowed, and a second execution SHALL need a new approval

#### Scenario: Timeout counts as deny

- **WHEN** the approval timeout elapses without an answer
- **THEN** the approval SHALL become denied and the command SHALL NOT run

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