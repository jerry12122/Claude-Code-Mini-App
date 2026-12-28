# side-question Specification

## Purpose

Let the owner ask a one-off question about a Claude or Codex conversation without adding anything to that conversation or disturbing a running turn.

## Requirements

### Requirement: Side question answers from the conversation without changing it

The system SHALL answer a side question using the context of the session's current agent conversation. The question and answer SHALL NOT be written to the session messages, the message queue, or the agent conversation.

#### Scenario: Ask while idle

- **GIVEN** a Claude session whose conversation contains the codeword PINEAPPLE
- **WHEN** the owner sends `/btw What was the codeword?`
- **THEN** the answer SHALL contain PINEAPPLE
- **AND** the stored message count and the agent conversation ID of the session SHALL be unchanged

#### Scenario: Later turn does not know the side question

- **GIVEN** a side question has been answered
- **WHEN** the owner sends a normal message
- **THEN** the turn SHALL resume the original agent conversation, which SHALL NOT contain the side question

---
### Requirement: Side question runs beside an active turn

The system SHALL accept a side question while a turn is running, and SHALL NOT interrupt, queue behind, or change the status of that turn.

#### Scenario: Ask during a running turn

- **WHEN** the owner sends a side question while a turn is running
- **THEN** the side question process SHALL start without waiting for the turn
- **AND** the session status and queue SHALL remain unchanged

---
### Requirement: Side question cannot use tools

The system SHALL block every tool call made by a side question regardless of the session permission mode and the user's allow rules.

#### Scenario: Session skips permissions

- **GIVEN** a session in `bypassPermissions` mode
- **WHEN** a side question asks the agent to create a file
- **THEN** no file SHALL be created and the side question SHALL still return an answer

#### Scenario: Settings try to disable blocking

- **GIVEN** the user settings or the session CLI arguments disable Claude hooks or allow a write tool
- **WHEN** a side question asks Claude to create a file
- **THEN** no file SHALL be created

#### Scenario: Codex tools cannot be confirmed off

- **WHEN** the Codex configuration cannot be read, the fork returns the original thread, or the forked sandbox is not read-only
- **THEN** the side question SHALL fail with code `failed` and SHALL NOT start a turn

---
### Requirement: Side question availability

The system SHALL accept side questions only from an owner chat connection of a session whose runner declares support. A rejected side question SHALL NOT be sent as a normal message.

#### Scenario: Availability by situation

- **WHEN** a side question is requested
- **THEN** the system SHALL respond according to the example table

##### Example: outcomes

| Session | Requester | Agent conversation exists | Result |
| --- | --- | --- | --- |
| claude | owner | yes | answered |
| claude | owner | no | code `no_context` |
| claude | guest | yes | code `forbidden` |
| claude | MCP connection | yes | code `forbidden` |
| codex | owner | yes | answered |
| antigravity | owner | yes | code `unsupported` |
| cursor | owner | yes | code `unsupported` |

---
### Requirement: Side question result stays with the requesting view

The system SHALL deliver the result only to the connection that asked. It SHALL end the process tree when the requester cancels, disconnects, sends a newer side question, or when 120 seconds have passed.

#### Scenario: Two open views

- **GIVEN** the same session is open in two browser tabs
- **WHEN** one tab sends a side question
- **THEN** only that tab SHALL receive the answer

#### Scenario: Closing the dialog cancels

- **WHEN** the owner closes the dialog before the answer arrives
- **THEN** the side question process tree SHALL be terminated

#### Scenario: Failure stays local

- **WHEN** a side question fails or times out
- **THEN** the dialog SHALL show the reason
- **AND** the system SHALL NOT pause the queue, record a session failure, or send a Telegram notification
