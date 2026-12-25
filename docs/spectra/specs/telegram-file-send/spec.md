# telegram-file-send Specification

## Purpose

Let an agent deliver a file from the server to the owner's Telegram chat, so it can be received on a phone.

## Requirements

### Requirement: Agent can send a session file to the owner over Telegram

The MCP tool `send_telegram_file` SHALL send one regular file as a Telegram document, preserving its bytes and file name, with an optional caption of at most 1024 characters.

#### Scenario: File inside the work directory is delivered

- **GIVEN** a session with a file `report.pdf` in its work directory and a configured bot token
- **WHEN** the tool is called with that path
- **THEN** the document is sent and the result contains the file name, size and sha256


<!-- @trace
source: telegram-file-send
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Only session files within limits are sendable

The system MUST reject, before contacting Telegram, any path that does not resolve to a regular file inside the session work directory or its upload area, any empty file, and any file larger than 50 MB.

#### Scenario: Symlink pointing outside is rejected

- **GIVEN** a symlink inside the work directory that targets a file outside it
- **WHEN** the tool is called with the symlink path
- **THEN** the call fails and nothing is sent

##### Example: size boundary

| File size | Result |
| --- | --- |
| 0 bytes | rejected |
| 52428800 bytes | sent |
| 52428801 bytes | rejected |


<!-- @trace
source: telegram-file-send
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: The server chooses the recipient

The system SHALL send only to the default notify user when that user is whitelisted, otherwise to the sole whitelisted user. The tool MUST NOT accept a recipient from the caller.

#### Scenario: Several users and no default

- **GIVEN** two whitelisted users and no default notify user
- **WHEN** the tool is called
- **THEN** it fails with a message asking to set the default notify user, and nothing is sent


<!-- @trace
source: telegram-file-send
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Deliveries are recorded in the session

After a successful send the system SHALL add a system message naming the file and its size to the session without starting an agent run.

#### Scenario: Record appears in chat

- **WHEN** a file is delivered
- **THEN** the session history contains one system message with the file name


<!-- @trace
source: telegram-file-send
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Failures never expose the bot token

Errors returned to the caller and written to logs MUST NOT contain the bot token.

#### Scenario: Network failure

- **GIVEN** the Telegram request fails at the network level
- **WHEN** the error is returned
- **THEN** the message does not contain the bot token

<!-- @trace
source: telegram-file-send
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->