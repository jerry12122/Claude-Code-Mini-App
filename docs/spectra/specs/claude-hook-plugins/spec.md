# claude-hook-plugins Specification

## Purpose

The claude-hook-plugins capability lets the owner extend chat sessions with plugins written in the Claude Code plugin and command hook format. The server runs these plugins itself, so the same plugin works for every agent and never delays or alters a sent message.

## Requirements

### Requirement: Plugin discovery
The system SHALL treat each direct child folder of `plugins/` in the server working directory whose name matches `^[a-z0-9][a-z0-9-]{0,63}$` as one plugin, and SHALL read its hooks from `hooks/hooks.json`. The `.claude-plugin/plugin.json` manifest SHALL be optional. The system SHALL re-read plugin files on every listing and every run, so that file changes take effect without a restart.

#### Scenario: No plugins folder
- **WHEN** the `plugins/` folder does not exist
- **THEN** the plugin list SHALL be empty and message sending SHALL behave as it does without this capability

#### Scenario: One broken plugin does not hide the others
- **WHEN** one plugin has an invalid `hooks/hooks.json` and another plugin is valid
- **THEN** both SHALL be listed, the broken one SHALL be reported as not runnable with a reason, and the valid one SHALL remain runnable


<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->

---
### Requirement: Unsupported plugin parts are reported
The system SHALL run only `UserPromptSubmit` hooks of type `command` that have an `args` array and use no placeholder other than `${CLAUDE_PLUGIN_ROOT}` and `${CLAUDE_PROJECT_DIR}`. The system SHALL list every other declared hook, every `modules` entry, and a manifest `hooks` field as unsupported for that plugin.

#### Scenario: Mixed plugin
- **WHEN** a plugin declares one supported `UserPromptSubmit` hook and one `PreToolUse` hook
- **THEN** the plugin SHALL be runnable and its unsupported list SHALL name `PreToolUse`

##### Example: classification
| Declaration | Runnable | Unsupported entry |
| --- | --- | --- |
| `UserPromptSubmit`, `command` with `args` | yes | none |
| `UserPromptSubmit`, `command` without `args` | no | shell-form hook |
| `UserPromptSubmit`, type `http` | no | hook type `http` |
| `modules: ["./register.tsx"]` only | no | Claude Code mod |
| `args` containing `${CLAUDE_PLUGIN_DATA}` | no | placeholder `${CLAUDE_PLUGIN_DATA}` |


<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->

---
### Requirement: Owner controls plugin activation
Every plugin SHALL be disabled until the owner enables it. The enabled state SHALL persist across restarts. Listing and changing plugins SHALL be limited to the owner. Enabling a plugin with no runnable hook SHALL be rejected with status 400, and an unknown plugin name SHALL be rejected with status 404.

#### Scenario: New plugin is off
- **WHEN** a valid plugin folder is added and the owner sends a message without enabling it
- **THEN** the plugin SHALL NOT run

#### Scenario: Guest cannot manage plugins
- **WHEN** a guest calls the plugin list or plugin update endpoint
- **THEN** the request SHALL be rejected and the enabled state SHALL remain unchanged


<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->

---
### Requirement: Plugins run once after an owner message is accepted
The system SHALL run all enabled plugins in the background when it first accepts a non-empty text message sent by the owner from a chat connection, including mid-turn messages. The message SHALL be delivered unchanged without waiting for any plugin. The system SHALL NOT run plugins for resent requests with an already accepted `request_id`, messages without a `request_id`, rejected messages, guest messages, messages sent through MCP, scheduled runs, automatic quota resumes, room wake-ups, shell commands, or Telegram chat sessions.

#### Scenario: Slow plugin does not delay the message
- **WHEN** an enabled plugin takes 10 seconds and the owner sends a message
- **THEN** the message SHALL be accepted and the agent run SHALL start before the plugin finishes

#### Scenario: Resend after reconnect
- **WHEN** the client sends the same `request_id` twice
- **THEN** each enabled plugin hook SHALL run exactly once

#### Scenario: Works for every agent
- **WHEN** the owner sends a message in a Codex session and in a Claude session
- **THEN** the enabled plugin SHALL run in both sessions

#### Scenario: Newer message replaces the pending run
- **WHEN** a second message, including one with only attachments, is accepted on the same connection while plugins for the first are still running
- **THEN** the system SHALL cancel the first plugin runs and SHALL NOT deliver their results


<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->

---
### Requirement: Claude Code compatible hook execution
The system SHALL start the hook executable directly without a shell, in the session working directory, with `CLAUDE_PLUGIN_ROOT` and `CLAUDE_PROJECT_DIR` set. It SHALL write one UTF-8 JSON object to stdin with the fields `session_id`, `transcript_path`, `cwd`, `permission_mode`, `hook_event_name` and `prompt`. The timeout SHALL be the hook `timeout` in seconds, defaulting to 30 and capped at 120. On timeout or cancellation the system SHALL terminate the whole process tree.

#### Scenario: Prompt with special characters
- **WHEN** the message contains quotes, newlines and Chinese text
- **THEN** the hook SHALL receive exactly the same text in `prompt`

#### Scenario: Timeout
- **WHEN** a hook with `timeout` 1 starts a child process and does not exit
- **THEN** both processes SHALL be terminated and the sent message SHALL be unaffected


<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->

---
### Requirement: Hook output handling
The system SHALL deliver a non-empty `systemMessage` from a hook that exits with code 0, limited to 10,000 characters, only to the connection that sent the message. Hook output SHALL NOT be stored, broadcast, or added to the model context. When a hook requests a block, the system SHALL deliver a notice stating that the message was already sent, together with the reason. Exit code 2 with empty stdout and a stderr containing `No such file` or `can't open` SHALL be treated as a missing program file, which is a failure and not a block request. Every other failure SHALL be written to the log without the prompt text and SHALL NOT be shown in the chat.

#### Scenario: Result mapping
- **WHEN** a hook finishes
- **THEN** the system SHALL map its result as listed in the example

##### Example: outputs
| Exit code | stdout | stderr | Shown in panel |
| --- | --- | --- | --- |
| 0 | `{"systemMessage":"Use something"}` | empty | `Use something` |
| 0 | `plain text` | empty | nothing |
| 0 | empty | empty | nothing |
| 0 | `{"decision":"block","reason":"secret found"}` | empty | already-sent notice with `secret found` |
| 2 | empty | `secret found` | already-sent notice with `secret found` |
| 2 | empty | `can't open file 'x.py'` | nothing, warning logged |
| 1 | empty | `traceback` | nothing, warning logged |


<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->

---
### Requirement: Plugin result panel
The chat view SHALL show plugin results above the message input as selectable plain text with line breaks preserved. The panel SHALL show only results for the latest message sent from that chat view, SHALL be dismissible, and SHALL be cleared when a new message is sent. A long result SHALL scroll inside the panel.

#### Scenario: Late result of an older message
- **WHEN** a result arrives whose `request_id` is not the latest sent message
- **THEN** the panel SHALL NOT show it

#### Scenario: Markup in plugin output
- **WHEN** a result contains `<img src=x onerror=alert(1)>`
- **THEN** the panel SHALL display it as literal text


<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->

---
### Requirement: English coach example plugin
The repository SHALL include an example plugin that returns grammar problems and better word choices for an English prompt, with short reasons and word meanings in Traditional Chinese and one corrected sentence. The example SHALL NOT call a model when the prompt starts with `/`, contains Chinese, Japanese or Korean characters, or has fewer than three English words. It SHALL produce no output when nothing needs fixing. It SHALL NOT run a model CLI found in the session working directory, and SHALL move on to the next CLI when one does not reply in time. Its instruction text SHALL be an editable file inside the plugin folder.

#### Scenario: Local filtering
- **WHEN** the example receives a prompt from the example table
- **THEN** it SHALL call the model only where the table says so

##### Example: filtering
| Prompt | Model called |
| --- | --- |
| `i wanna build a shit` | yes |
| `/compact` | no |
| `幫我修 this bug please now` | no |
| `ok thanks` | no |

<!-- @trace
source: claude-hook-plugins
updated: 2026-12-28
code:
  - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
  - docs/examples/plugins/english-coach/README.md
  - docs/examples/plugins/english-coach/coach.py
  - docs/examples/plugins/english-coach/hooks/hooks.json
  - docs/examples/plugins/english-coach/instruction.txt
  - docs/prototypes/claude-hook-plugins.svg
  - internal/api/plugins.go
  - internal/db/plugin_settings.go
  - internal/plugins/plugins.go
  - internal/plugins/run.go
  - internal/server/routes.go
  - internal/static/js/chat/ChatView.js
  - internal/static/js/chat/PluginPanel.js
  - internal/static/js/hooks/pluginMessages.js
  - internal/static/js/hooks/useChatSocket.js
  - internal/static/js/ui/PluginSettings.js
  - internal/static/js/ui/SettingsModal.js
  - internal/static/js/ui/SettingsParts.js
  - internal/ws/conn.go
  - internal/ws/conn_plugins.go
  - internal/ws/conn_setup.go
  - internal/ws/conn_steer.go
  - internal/ws/dispatch.go
tests:
  - docs/examples/plugins/english-coach/test_coach.py
  - internal/arch/arch_test.go
  - internal/db/plugin_settings_test.go
  - internal/plugins/plugins_test.go
  - internal/plugins/run_test.go
  - internal/server/plugin_settings_test.go
  - internal/ws/conn_plugins_test.go
  - scripts/plugin-messages.test.cjs
-->
