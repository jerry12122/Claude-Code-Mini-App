# claude-ask-auto-allow Specification

## Purpose

The claude-ask-auto-allow capability lets a Claude session keep working without asking the owner about every deletion or network command. Each such request passes three gates: fixed rules that allow what is understood and harmless, an independent AI review that allows what it judges safe, and the owner, who is asked only about the rest with a plain-language explanation. It is a single global switch that is off by default, and every automatic allow leaves an audit trail so nothing is allowed silently.

## Requirements

### Requirement: Global auto-allow switch
The system SHALL store a boolean general setting `claudeAutoAllowAsk` on the server, defaulting to `false` when no value has been saved. The settings page "General" section SHALL expose this switch and persist changes immediately; turning it on SHALL require an explicit confirmation that states harmless requests will run without asking the owner and that the review can be wrong. Guest (shared-session) identities SHALL NOT be able to read or change this setting.

#### Scenario: Default is off
- **WHEN** the general settings have never been saved
- **THEN** `claudeAutoAllowAsk` SHALL read as `false`

#### Scenario: Turning on needs confirmation
- **WHEN** the owner flips the switch on in the settings page
- **THEN** the page SHALL show a confirmation and SHALL save `true` only after the owner confirms

#### Scenario: Guest cannot change it
- **WHEN** a guest token requests the general settings endpoint
- **THEN** the request SHALL be rejected with a forbidden status and the stored value SHALL NOT change


<!-- @trace
source: claude-ask-auto-allow
updated: 2026-11-18
code:
  - internal/api/settings.go
  - internal/ws/attachment.go
  - scripts/composer-attachment.test.py
  - internal/static/js/chat/ChatHeader.js
  - internal/db/general_settings.go
  - internal/static/js/ui/SettingsModal.js
  - internal/static/index.html
  - internal/ws/claudeperm.go
  - internal/ws/quota_guard.go
  - internal/ws/handler.go
  - docs/plan/todo/claude-permission-prompt.md
  - internal/db/attachment.go
  - internal/static/js/chat/GitControls.js
  - VERSION
  - internal/db/room.go
  - internal/api/rooms.go
  - internal/version/version.go
  - scripts/console-usability.test.cjs
  - internal/static/js/session/RoomView.js
  - CHANGELOG.md
  - README.md
  - README.zh-TW.md
  - internal/server/server.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/core/core.js
  - internal/static/js/session/RoomsSection.js
  - internal/db/db.go
  - internal/db/queue.go
  - internal/db/quota_resume.go
  - scripts/general-settings-ui.test.cjs
  - docs/plan/todo.md
  - internal/static/js/session/RoomControls.js
  - internal/db/session.go
  - internal/static/js/chat/SessionActionCards.js
  - scripts/fake-claude.cjs
  - cmd/desktop/desktop_windows_amd64.syso
tests:
  - internal/server/guest_test.go
  - internal/api/general_settings_test.go
  - internal/api/session_instruction_test.go
  - internal/ws/quota_guard_test.go
  - cmd/desktop/install_windows_test.go
  - internal/db/room_workflow_test.go
  - scripts/browser/test_rooms.py
  - internal/ws/attachment_test.go
  - internal/db/quota_resume_test.go
  - internal/ws/claudeperm_test.go
  - internal/api/rooms_test.go
  - internal/db/general_settings_test.go
-->

---
### Requirement: Dangerous commands reach the permission channel
When `claudeAutoAllowAsk` is true and a Claude run starts in `bypassPermissions` or `auto`, the system SHALL pass the CLI additional `ask` rules for deletion and network commands in Bash and PowerShell, merged with the owner's own rules. It SHALL NOT add them when the switch is off, when the session's custom arguments already contain `--settings`, or when the owner chose to rerun one turn without permissions.

#### Scenario: Plain rm is checked
- **WHEN** the switch is on and Claude runs `rm notes.txt` in a `bypassPermissions` session whose owner has no ask rule for it
- **THEN** the request SHALL go through the three gates before it runs

---
### Requirement: Automatic allow for ask-rule prompts
When `claudeAutoAllowAsk` is true and a Claude run whose session permission mode is `bypassPermissions` or `auto` receives a tool permission request through the permission prompt channel, the system SHALL decide it in this order:

1. Rules: a Bash command SHALL be allowed when every `rm` and `curl` in it is fully understood and harmless. Harmless deletions are inside a temporary folder, products of the same command, items this session created, rebuildable build output, files committed to git, or files first created in this turn. Harmless requests only read a page or talk to this computer. Anything the parser cannot resolve SHALL NOT be allowed by rules, including a folder change, assignment, or write that might not have run.
2. Review: an independent AI call without tools, session, or user settings SHALL judge the request from the recent conversation, the exact command, and facts collected by the server. Only an explicit allow SHALL count. A failure, timeout, unreadable answer, or over-long content SHALL count as not allowed. Actions the owner refused in this turn SHALL be given to the review as a reason to ask.
3. Owner: every other request SHALL be shown in the permission panel.

In `auto` mode, a request that is neither a deletion nor a network command SHALL NOT be allowed by the review, because it usually comes from Claude's own classifier.

An automatic allow SHALL use the original tool input, without recording a pending permission, without changing the session status to awaiting confirmation, without broadcasting a permission request to clients, and without sending a Telegram confirmation notice. The setting SHALL be read at the moment each request arrives, so a change applies to later requests without restarting the server or reconnecting.

#### Scenario: Ask rule is allowed automatically
- **WHEN** the switch is on, the session is in `bypassPermissions`, and Claude requests `Bash` with command `curl --version` which matches an ask rule
- **THEN** the run SHALL continue with the command allowed and no permission panel SHALL be shown

#### Scenario: Cleaning a temporary folder is not asked
- **WHEN** Claude requests `B=/tmp/x && rm -rf $B && mkdir $B && make test; rm -rf $B`
- **THEN** the rules SHALL allow it without a review

#### Scenario: Deleting the owner's files is asked
- **WHEN** Claude requests `rm -rf ~/Pictures/2019` and nothing shows the owner asked for it
- **THEN** the panel SHALL be shown with what it would do and why the owner is asked

#### Scenario: Review fails
- **WHEN** the review times out or answers in another format
- **THEN** the panel SHALL be shown and SHALL say the review did not finish

#### Scenario: Switch off keeps the panel
- **WHEN** the switch is off and the same request arrives
- **THEN** the system SHALL ask the owner through the existing permission panel and wait

#### Scenario: Switch flipped between requests
- **WHEN** the switch is off for the first request in a run and the owner turns it on before a second request in the same run
- **THEN** the first request SHALL keep its panel and the second request SHALL be allowed automatically

##### Example: applicability
| Switch | Session permission mode | Request | Result |
|--------|-------------------------|---------|--------|
| on | `bypassPermissions` | tool permission via ask rule | allowed when a rule or the review says so, otherwise panel shown |
| on | `auto` | deletion or network command | allowed when a rule or the review says so, otherwise panel shown |
| on | `auto` | other request | panel shown with the review's explanation |
| off | `bypassPermissions` | tool permission via ask rule | panel shown |
| on | `default` | tool permission | existing flow, no automatic allow; command panels carry an explanation |
| on | `acceptEdits` | tool permission | existing flow, no automatic allow; command panels carry an explanation |
| on | `bypassPermissions` | `AskUserQuestion` | question shown to the owner |
| on | `bypassPermissions` | tool blocked by a `deny` rule | still blocked |


<!-- @trace
source: claude-ask-auto-allow
updated: 2026-11-18
code:
  - internal/api/settings.go
  - internal/ws/attachment.go
  - scripts/composer-attachment.test.py
  - internal/static/js/chat/ChatHeader.js
  - internal/db/general_settings.go
  - internal/static/js/ui/SettingsModal.js
  - internal/static/index.html
  - internal/ws/claudeperm.go
  - internal/ws/quota_guard.go
  - internal/ws/handler.go
  - docs/plan/todo/claude-permission-prompt.md
  - internal/db/attachment.go
  - internal/static/js/chat/GitControls.js
  - VERSION
  - internal/db/room.go
  - internal/api/rooms.go
  - internal/version/version.go
  - scripts/console-usability.test.cjs
  - internal/static/js/session/RoomView.js
  - CHANGELOG.md
  - README.md
  - README.zh-TW.md
  - internal/server/server.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/core/core.js
  - internal/static/js/session/RoomsSection.js
  - internal/db/db.go
  - internal/db/queue.go
  - internal/db/quota_resume.go
  - scripts/general-settings-ui.test.cjs
  - docs/plan/todo.md
  - internal/static/js/session/RoomControls.js
  - internal/db/session.go
  - internal/static/js/chat/SessionActionCards.js
  - scripts/fake-claude.cjs
  - cmd/desktop/desktop_windows_amd64.syso
tests:
  - internal/server/guest_test.go
  - internal/api/general_settings_test.go
  - internal/api/session_instruction_test.go
  - internal/ws/quota_guard_test.go
  - cmd/desktop/install_windows_test.go
  - internal/db/room_workflow_test.go
  - scripts/browser/test_rooms.py
  - internal/ws/attachment_test.go
  - internal/db/quota_resume_test.go
  - internal/ws/claudeperm_test.go
  - internal/api/rooms_test.go
  - internal/db/general_settings_test.go
-->

---
### Requirement: Explained permission panel
A panel shown after a review SHALL state in plain language what the action does and why the owner is asked, above the exact command. When there is no such explanation, the panel SHALL show the agent's own description marked as written by the AI. The Telegram notice SHALL carry the same explanation.

When every deletion target of the command is known, the panel SHALL also offer to allow it and stop asking about deletions inside the listed folders until the turn ends. The system SHALL NOT offer this for a drive root, the home folder or its standard library folders, a repository root, or protected folders such as `.git` and `.ssh`.

#### Scenario: Several deletions in one folder
- **WHEN** the owner chooses to stop asking for `D:\photos` and Claude then deletes another item inside it in the same turn
- **THEN** the second deletion SHALL run without a panel and SHALL be recorded, and the next turn SHALL ask again

---
### Requirement: Audit trail for automatic allows
For every automatic allow the system SHALL store one audit record on the reply of the current turn, separate from the reply body, containing the tool name, the full display content, the reason it was allowed, and the time. The display content SHALL be the command text for `Bash` and the pretty-printed input JSON for other tools, truncated to 20,000 characters with a truncation note when longer. The system SHALL write a server log entry with the session identifier, tool name, and a summary truncated to 200 characters with an ellipsis marker when longer. The summary SHALL be the command text for `Bash` and the compact input JSON for other tools. The chat view SHALL show at most one collapsed line under the reply body and above the timestamp; expanding it SHALL list each record as plain text without Markdown. Shared-session guests SHALL receive each record's content truncated to 200 characters by the server. Records already written into older reply bodies SHALL stay unchanged. A live `auto_allow` event SHALL carry only the new record, the reply id, and the current record count; the chat view SHALL append that record when the count matches, and SHALL reload from sync or history when it does not.

#### Scenario: Bash command is recorded
- **WHEN** a `Bash` request with command `curl --version` is allowed automatically
- **THEN** the turn reply body SHALL NOT contain the command, the reply SHALL carry an audit record naming `Bash` and `curl --version`, and the server log SHALL contain an entry for it

#### Scenario: Long input is truncated
- **WHEN** an automatically allowed `Bash` command is 500 characters long
- **THEN** the stored display content SHALL keep all 500 characters, and the log summary SHALL hold at most 200 characters of it plus the truncation marker

#### Scenario: Guest sees a short record
- **WHEN** a guest loads a shared session whose reply has an automatic-allow record longer than 200 characters
- **THEN** the server SHALL send that record's content truncated to 200 characters


<!-- @trace
source: claude-ask-auto-allow
updated: 2026-11-18
code:
  - internal/api/settings.go
  - internal/ws/attachment.go
  - scripts/composer-attachment.test.py
  - internal/static/js/chat/ChatHeader.js
  - internal/db/general_settings.go
  - internal/static/js/ui/SettingsModal.js
  - internal/static/index.html
  - internal/ws/claudeperm.go
  - internal/ws/quota_guard.go
  - internal/ws/handler.go
  - docs/plan/todo/claude-permission-prompt.md
  - internal/db/attachment.go
  - internal/static/js/chat/GitControls.js
  - VERSION
  - internal/db/room.go
  - internal/api/rooms.go
  - internal/version/version.go
  - scripts/console-usability.test.cjs
  - internal/static/js/session/RoomView.js
  - CHANGELOG.md
  - README.md
  - README.zh-TW.md
  - internal/server/server.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/core/core.js
  - internal/static/js/session/RoomsSection.js
  - internal/db/db.go
  - internal/db/queue.go
  - internal/db/quota_resume.go
  - scripts/general-settings-ui.test.cjs
  - docs/plan/todo.md
  - internal/static/js/session/RoomControls.js
  - internal/db/session.go
  - internal/static/js/chat/SessionActionCards.js
  - scripts/fake-claude.cjs
  - cmd/desktop/desktop_windows_amd64.syso
tests:
  - internal/server/guest_test.go
  - internal/api/general_settings_test.go
  - internal/api/session_instruction_test.go
  - internal/ws/quota_guard_test.go
  - cmd/desktop/install_windows_test.go
  - internal/db/room_workflow_test.go
  - scripts/browser/test_rooms.py
  - internal/ws/attachment_test.go
  - internal/db/quota_resume_test.go
  - internal/ws/claudeperm_test.go
  - internal/api/rooms_test.go
  - internal/db/general_settings_test.go
-->

---
### Requirement: Scope limits
The automatic allow SHALL NOT affect `deny` rules, SHALL NOT answer `AskUserQuestion` questions, SHALL NOT apply to agents other than Claude, and SHALL NOT apply to a run whose session permission mode is neither `bypassPermissions` nor `auto`. It is a safeguard against mistakes and simple attacks, not a sandbox: actions inside a script or program are not visible to it. A request that is waiting in a panel when the switch is turned on SHALL stay waiting for the owner's answer.

#### Scenario: Question still asked
- **WHEN** the switch is on and Claude calls `AskUserQuestion` in a `bypassPermissions` session
- **THEN** the question SHALL be shown to the owner and the run SHALL wait for the answer

#### Scenario: Waiting panel is untouched
- **WHEN** a permission panel is already waiting and the owner turns the switch on
- **THEN** that panel SHALL remain until the owner answers it

<!-- @trace
source: claude-ask-auto-allow
updated: 2026-11-18
code:
  - internal/api/settings.go
  - internal/ws/attachment.go
  - scripts/composer-attachment.test.py
  - internal/static/js/chat/ChatHeader.js
  - internal/db/general_settings.go
  - internal/static/js/ui/SettingsModal.js
  - internal/static/index.html
  - internal/ws/claudeperm.go
  - internal/ws/quota_guard.go
  - internal/ws/handler.go
  - docs/plan/todo/claude-permission-prompt.md
  - internal/db/attachment.go
  - internal/static/js/chat/GitControls.js
  - VERSION
  - internal/db/room.go
  - internal/api/rooms.go
  - internal/version/version.go
  - scripts/console-usability.test.cjs
  - internal/static/js/session/RoomView.js
  - CHANGELOG.md
  - README.md
  - README.zh-TW.md
  - internal/server/server.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/core/core.js
  - internal/static/js/session/RoomsSection.js
  - internal/db/db.go
  - internal/db/queue.go
  - internal/db/quota_resume.go
  - scripts/general-settings-ui.test.cjs
  - docs/plan/todo.md
  - internal/static/js/session/RoomControls.js
  - internal/db/session.go
  - internal/static/js/chat/SessionActionCards.js
  - scripts/fake-claude.cjs
  - cmd/desktop/desktop_windows_amd64.syso
tests:
  - internal/server/guest_test.go
  - internal/api/general_settings_test.go
  - internal/api/session_instruction_test.go
  - internal/ws/quota_guard_test.go
  - cmd/desktop/install_windows_test.go
  - internal/db/room_workflow_test.go
  - scripts/browser/test_rooms.py
  - internal/ws/attachment_test.go
  - internal/db/quota_resume_test.go
  - internal/ws/claudeperm_test.go
  - internal/api/rooms_test.go
  - internal/db/general_settings_test.go
-->