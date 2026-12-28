# telegram-permission-buttons Specification

## Purpose

Let the owner answer a mid-turn tool permission request from the Telegram notification itself, without weakening who can approve or what they can see before approving.

## Requirements

### Requirement: Telegram permission buttons are opt-in

The system SHALL store a boolean general setting `telegramPermissionButtons` that defaults to `false`. While it is off, or no bot token is configured, the system SHALL send the existing notification text without buttons and SHALL NOT poll Telegram for updates.

#### Scenario: Default behavior is unchanged

- **GIVEN** the setting has never been saved
- **WHEN** a turn asks for permission
- **THEN** the notification SHALL have no buttons and no update polling SHALL run

#### Scenario: Turning on applies without restart

- **WHEN** the owner turns the setting on
- **THEN** polling SHALL start without restarting the server, and the next mid-turn permission request SHALL include buttons

---
### Requirement: Notification shows the full request before allowing

The system SHALL offer the allow button only when the message contains the tool name and the complete tool content. Tool content SHALL be sent as plain text, list every parameter of the call, and show control and invisible formatting characters as visible codes. Permission requests that are not waiting inside a running turn SHALL keep the existing notification.

#### Scenario: Buttons by request

- **WHEN** a permission notification is sent with the setting on
- **THEN** its buttons SHALL follow the example table

##### Example: buttons

| Request | App lock enabled | Buttons |
| --- | --- | --- |
| Bash, `git push`, fits in one message | no | allow, deny |
| Write, content exceeds one message | no | deny |
| ACP request without the full tool input | no | deny |
| ACP request that cannot be allowed once | no | deny |
| Bash, `git push`, fits in one message | yes | deny |
| Retry after `permission_denials` | no | none, existing text |

---
### Requirement: Answer applies to one request only

Each mid-turn permission request SHALL have its own unguessable identifier. A button press SHALL resolve only the request with that identifier, and only the first answer from any interface SHALL take effect.

#### Scenario: Allow from Telegram

- **WHEN** the recipient presses allow on a waiting request
- **THEN** the turn SHALL continue with that tool call allowed once
- **AND** the stored permission mode SHALL be unchanged

#### Scenario: Allow is checked again when pressed

- **GIVEN** a message with an allow button was sent and the app lock was enabled afterwards
- **WHEN** the recipient presses allow
- **THEN** the request SHALL keep waiting and the recipient SHALL be told to allow it in the app

#### Scenario: Old button does not approve a newer request

- **GIVEN** request A was answered and the same session now waits on request B
- **WHEN** the recipient presses allow on the message of request A
- **THEN** request B SHALL keep waiting and the recipient SHALL be told that request A is no longer valid

#### Scenario: Two interfaces answer at once

- **WHEN** the app sends deny and Telegram sends allow for the same request
- **THEN** exactly one decision SHALL take effect and both interfaces SHALL end up showing that decision

#### Scenario: Server restarted

- **WHEN** a button from before a server restart is pressed
- **THEN** the system SHALL change nothing and SHALL report the request as no longer valid

---
### Requirement: Only the notified user can answer

The system SHALL accept a button press only when the pressing user is the recipient of that notification and is currently on the whitelist.

#### Scenario: Another account presses the button

- **WHEN** a user other than the recipient presses a button
- **THEN** the request SHALL keep waiting and the system SHALL log the attempt without the tool content

#### Scenario: Recipient removed from the whitelist

- **WHEN** the recipient is no longer on the whitelist and presses allow
- **THEN** the request SHALL keep waiting

---
### Requirement: Message reflects the outcome

When a request ends, the system SHALL replace the buttons on its Telegram message with the outcome, including when it was answered in the app or cancelled.

#### Scenario: Answered in the app

- **WHEN** the owner denies the request in the app
- **THEN** the Telegram message SHALL show that it was denied and SHALL have no buttons

#### Scenario: Request ended before the message was delivered

- **WHEN** the request is resolved while the notification is still being sent
- **THEN** the message SHALL be updated to the outcome after delivery

---
### Requirement: Receiver conflicts are visible

When Telegram reports that another receiver or a webhook is active, the system SHALL NOT remove it, SHALL retry every 60 seconds, and SHALL show the conflict in settings. While the conflict lasts, permission notifications SHALL use the existing text without buttons. The in-app permission panel SHALL keep working.

#### Scenario: Webhook already configured

- **WHEN** polling receives status 409
- **THEN** settings SHALL show a conflict and the webhook SHALL remain configured
