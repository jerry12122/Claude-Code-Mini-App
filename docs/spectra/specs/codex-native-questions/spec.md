# codex-native-questions Specification

## Purpose

Codex native questions provide an explicit owner-selected Plan conversation mode with structured user-choice requests. The capability preserves normal exec sessions and reuses MiniApp's question lifecycle while retaining native request identity and answer confidentiality.

## Requirements

### Requirement: Native verification gates product enablement

The system MUST NOT enable or claim the native question route as implemented until the pinned official CLI has passed an isolated mock-provider sequence proving configuration isolation, Plan blocking questions, same-ID answers, terminal completion, cross-process resume and return to exec on the same synthetic provider thread. Fake protocol tests and structurally valid planning artifacts SHALL NOT substitute for this gate.

Windows protocol/persistence source parity SHALL be assessed before implementation; Windows checks requiring the new Go transport SHALL run after that transport exists and before product delivery. Verification SHALL distinguish platform-common native Linux protocol evidence from separate Windows fake-child, stdio framing/EOF, process-tree cleanup, executable/argv/cwd and persistence-path/source-parity checks. Linux native PASS SHALL NOT be represented as Windows native PASS. Product enablement SHALL require independent review of both evidence sets and SHALL remain blocked on platform-specific protocol/persistence incompatibility or unresolved safety gates.

#### Scenario: Linux protocol evidence is available

- **WHEN** the pinned official Linux CLI completes the isolated sequence in a task-owned network-none container
- **THEN** the record SHALL report Linux native results and Windows native NOT_RUN separately, and SHALL NOT waive Windows platform checks or identity, blocking, privacy, resume or exec-continuity requirements

#### Scenario: Isolation cannot be established

- **WHEN** a reachable configuration, authentication, MCP or skill source cannot be isolated without inspecting personal data
- **THEN** the native CLI and provider SHALL NOT be started for verification, and the gate SHALL record the exact unresolved source as blocked rather than PASS

#### Scenario: Isolated native sequence completes

- **WHEN** an approved clean environment runs the pinned CLI against a loopback mock provider and proves every required identity and lifecycle assertion
- **THEN** the verification record SHALL distinguish native mock-provider results from paid or real-provider compatibility and SHALL permit subsequent product implementation review


<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->

---
### Requirement: Explicit Codex mode preserves ordinary execution

The system SHALL persist codex_mode as exec or questions for Codex sessions, default all existing sessions to exec, and use questions only after an owner explicitly selects it. Mode changes SHALL be rejected while the session has an active task, pending question/permission/shell request, queued input or unfinished RunNow cancellation. The selector SHALL identify questions as Plan planning work. Non-Codex sessions SHALL reject the setting.

#### Scenario: Existing conversation remains ordinary

- **WHEN** an existing Codex session is loaded after the schema expansion
- **THEN** its mode SHALL be exec and its provider thread, history, instructions, model and effort SHALL remain unchanged

#### Scenario: Owner changes an idle mode

- **WHEN** the owner selects questions on a fully idle Codex session with an empty queue
- **THEN** the server SHALL persist and broadcast questions without resetting the provider thread, and the next accepted turn SHALL use native Plan

#### Scenario: Busy or unauthorized mode changes

- **WHEN** a busy session, non-Codex session, guest, MCP client or room-wake connection attempts to change codex_mode
- **THEN** the server SHALL return busy, invalid or forbidden as applicable and SHALL preserve the previous mode


<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->

---
### Requirement: Questions use one native process per turn

The system SHALL use one short-lived app-server stdio process per questions turn and a short-lived no-model control process when leaving questions on an existing thread, retain exec for ordinary mode, and preserve cwd, explicit provider thread identity, creation-only instructions, model, effort and the existing permission-policy intent. It SHALL NOT enable the Default-mode request-user-input feature, use PTY or a shared daemon, or replay a failed native prompt through exec. Returning to exec SHALL preserve the same provider thread after the verification gate proves that transition. The gate MUST prove ordinary execution mode is restored; exec exit success and history markers alone SHALL NOT substitute for an explicit mode transition. Persisted Plan instructions without a verified mode exit SHALL keep product enablement blocked; prompt-only overrides, rollout mutation and replacement threads SHALL NOT bypass the gate.

Returning an existing questions thread to exec SHALL call the pinned official thread/settings/update with explicit Default mode and null developer_instructions selecting built-in instructions, without turn/start or any model generation. The mode-change admission reservation SHALL exclude competing dispatch and mode changes. MiniApp SHALL commit and broadcast exec only after matching Default confirmation and control-process cleanup. Errors, cancellation or uncertain cleanup SHALL preserve MiniApp's previous mode and SHALL NOT submit or replay a user prompt. If provider settings changed before a MiniApp persistence failure, a subsequent explicit questions turn SHALL set Plan; a repeated owner mode change SHALL converge through the idempotent setter. New threads and untouched ordinary sessions SHALL NOT incur this control process. Tool names alone SHALL NOT determine mode: the latest effective collaboration directive and the pinned tool availability/handler constraints SHALL govern verification.

#### Scenario: Existing Plan thread exits without a model turn

- **WHEN** an idle owner changes an existing questions thread to exec
- **THEN** the system SHALL confirm the official no-model Default settings update and reclaim its control process before committing exec, and the next real user prompt SHALL use ordinary exec on that same thread

#### Scenario: Mode exit fails before MiniApp commit

- **WHEN** settings update, confirmation, child cleanup or MiniApp persistence fails or is cancelled
- **THEN** MiniApp SHALL retain its previous mode, release its admission reservation, report the error and SHALL NOT generate a hidden cleanup turn or replay the next user prompt

#### Scenario: Native turn succeeds

- **WHEN** an owner starts a supported questions turn
- **THEN** the system SHALL initialize one native process, start or resume the explicit thread, start Plan, stream normal output and complete once after terminal and process cleanup

#### Scenario: Return to ordinary execution

- **WHEN** the owner switches an idle questions conversation to exec and sends a message
- **THEN** the ordinary exec resume SHALL use the same provider thread and retain the verified synthetic-context continuity contract

#### Scenario: Unsupported protocol does not silently retry

- **WHEN** the native process returns an unsupported method, malformed terminal sequence or EOF before completion
- **THEN** the system SHALL report failure, clear its pending question and reclaim its own process without resending the accepted prompt through another route


<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->

---
### Requirement: Native identity and answer shape remain intact

The system SHALL bind each pending question to the MiniApp session, run generation, original RPC ID value/type, provider threadId, turnId, itemId and question IDs. It SHALL generate a separate web request_id and SHALL NOT accept provider routing from the browser. Answers SHALL map native question IDs to string arrays and SHALL NOT be keyed by displayed question text or treated as tool-approval decisions.

#### Scenario: Equal text has distinct identity

- **WHEN** one request contains question IDs a and b with the same displayed question text
- **THEN** the answers SHALL remain separate under a and b and SHALL be returned using the original RPC ID

#### Scenario: Duplicate, stale or cross-session answer

- **WHEN** an answer refers to a consumed, cancelled, foreign-session or previous-generation web request_id
- **THEN** it SHALL return question_error and SHALL produce no provider write

#### Scenario: Unsupported question shape

- **WHEN** a native request exceeds the documented application input limits, contains duplicate IDs or cannot be represented without losing required semantics
- **THEN** the system SHALL explicitly reject it and end the pending interaction without truncating questions, manufacturing answers or waiting indefinitely


<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->

---
### Requirement: Owner-only question rendering protects secrets and Other semantics

The system SHALL reuse the existing question card and owner-only answer rules. Nullable options SHALL render a text question; when options exist, isOther SHALL govern free text and options SHALL remain mutually exclusive. Secret answers SHALL use masked input and SHALL remain only in transient memory until provider submission; they SHALL NOT enter MiniApp logs, history, activity, database, browser storage, broadcasts or reconnect payloads. Claude's existing question shape SHALL remain compatible.

#### Scenario: Secret text is answered

- **WHEN** the owner submits a secret text answer
- **THEN** only the matching native response SHALL receive it and all MiniApp persistence, broadcast and reconnect evidence SHALL exclude the answer value

#### Scenario: Other is disallowed

- **WHEN** an options question has isOther false and an owner sends free text
- **THEN** the server SHALL reject that answer without resolving the native question

#### Scenario: Guest and automated connections cannot answer

- **WHEN** a guest including an editor, MCP client or room-wake connection sends question_answer
- **THEN** the system SHALL reject it even if the request ID is known, with no native response written


<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->

---
### Requirement: Pending lifecycle retains admission and cancellation guarantees

Only blocking native questions SHALL enter AWAITING_INPUT. The task SHALL remain active while waiting. Owner browser reconnection to a live backend turn SHALL re-send the same pending definition and web request_id without restarting the thread or replaying the prompt; secret input SHALL be cleared on disconnect. Native resolution, terminal completion/failure, interrupt, timeout and process EOF SHALL invalidate the matching pending request once. Stop SHALL pause the queue, and RunNow SHALL wait for old-turn cleanup before starting another turn.

#### Scenario: Browser reconnects during a question

- **WHEN** the owner reconnects while the same backend process and native turn remain live
- **THEN** it SHALL receive the same pending web request_id and question definition without secret answer data or an additional prompt submission

#### Scenario: Cancellation races an answer and RunNow

- **WHEN** cancellation races a submitted answer and a RunNow request
- **THEN** at most one native response SHALL be written, late answers SHALL be rejected, and the next turn SHALL start only after the previous process has finished cleanup

#### Scenario: Nonblocking request is received

- **WHEN** the questions route receives isBlocking false
- **THEN** it SHALL report an unsupported interaction instead of pretending that the provider is waiting for a blocking answer


<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->

---
### Requirement: Unsupported execution sources fail explicitly

The system SHALL reject questions execution from shared-session guest input, MCP/background dispatch and Room member jobs while retaining their ordinary exec behavior. It SHALL NOT silently change questions to exec, allow automated answers, reset the provider thread or duplicate an accepted queue item or Room completion report.

#### Scenario: A Room or shared-input source reaches questions mode

- **WHEN** a Room job or guest/MCP/background source attempts to start a questions turn
- **THEN** the system SHALL return an explicit unsupported-source error at the admission boundary and SHALL NOT start a native process or create duplicate receipts/reports


<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->

---
### Requirement: Delivery excludes unrelated changes

The system change SHALL retain ordinary exec and existing Claude/non-Codex behavior, pass affected lifecycle, security, UI and architecture checks, and receive independent conformance/code review before a local feature-only commit. The commit SHALL exclude all pre-existing dirty changes and SHALL NOT be pushed or released by this workflow.

#### Scenario: Shared dirty files are staged

- **WHEN** a reviewed feature patch touches a file with pre-existing changes
- **THEN** only the feature delta SHALL be staged, its independent HEAD-based content SHALL be checked, and unrelated dirty content SHALL remain uncommitted

<!-- @trace
source: codex-native-questions
updated: 2026-12-02
code:
  - internal/static/js/chat/ChatView.js
  - internal/server/server.go
  - internal/api/rooms.go
  - internal/static/js/chat/ComposerTools.js
  - internal/static/js/chat/ChatHeader.js
  - internal/static/js/hooks/rooms.js
  - docs/examples/miniapp-pm-example/references/authoring-guide.md
  - docs/getting-started.zh-TW.md
  - internal/api/session.go
  - internal/static/js/hooks/useRoomApproval.js
  - internal/config/password.go
  - internal/db/room_workflow.go
  - internal/codex/app_server_job_other.go
  - internal/ws/conn.go
  - scripts/composer-attachment.test.py
  - internal/config/config.go
  - scripts/rooms.test.cjs
  - internal/config/password_migrate.go
  - internal/ws/codex_mode.go
  - internal/ws/broadcast.go
  - internal/ws/operation_approval.go
  - internal/ws/queue_batch.go
  - internal/api/settings.go
  - .github/release-header.md
  - internal/static/js/hooks/useRoomTimeline.js
  - internal/ws/conn_loop.go
  - internal/ws/instruction.go
  - internal/antigravity/runner.go
  - scripts/mobile-composer-mock.test.py
  - README.md
  - internal/quota/codex.go
  - internal/config/password_replace_windows.go
  - internal/codex/app_server.go
  - internal/static/js/session/RoomApprovalCard.js
  - internal/server/password_change.go
  - internal/static/js/setup/SetupWizard.js
  - internal/ws/handler.go
  - docs/third-party-dependencies.md
  - internal/db/migrate.go
  - internal/static/js/session/RoomControls.js
  - internal/static/js/ui/SettingsModal.js
  - internal/server/room.go
  - internal/static/js/session/RoomView.js
  - internal/codex/app_server_job_windows.go
  - internal/codex/app_server_question.go
  - scripts/queue-ui-focused.test.py
  - internal/config/password_replace_unix.go
  - internal/agent/runner.go
  - docs/getting-started.md
  - internal/mcp/tools.go
  - internal/static/js/vendor/tailwind.css
  - internal/ws/sync.go
  - internal/ws/taskmanager.go
  - scripts/image-receipt-ui.test.cjs
  - internal/auth/session.go
  - internal/static/js/chat/SessionActionCards.js
  - internal/ws/conn_agent.go
  - docs/code-signing-policy.md
  - internal/ws/conn_queue.go
  - scripts/password-change.test.cjs
  - internal/codex/app_server_schema.go
  - internal/codex/app_server_job_linux.go
  - internal/ws/question.go
  - internal/ws/dispatch.go
  - internal/static/js/hooks/useChatSocket.js
  - scripts/compact-ui.harness.cjs
  - internal/static/js/app.js
  - internal/static/js/ui/uiAtoms.js
  - internal/codex/app_server_protocol.go
  - internal/db/session.go
  - internal/ws/conn_setup.go
  - scripts/setup-wizard.test.cjs
  - scripts/telegram-chat.test.cjs
  - internal/db/queue.go
  - internal/config/setup.go
  - README.zh-TW.md
  - scripts/compactfake/main.go
  - internal/api/share.go
  - internal/static/js/ui/PasswordSettings.js
  - internal/codex/runner.go
  - internal/config/password_change.go
  - internal/static/js/session/RoomMessageBubble.js
  - internal/db/workflow_guards.go
  - internal/db/session_delete.go
  - internal/static/index.html
  - internal/ws/conn_compact.go
  - internal/db/input_receipt.go
  - docs/privacy.md
  - internal/static/js/core/core.js
  - scripts/room_indicator_visual.py
  - scripts/mobile-ui-smoothness.test.py
  - internal/static/js/setup/setupForm.js
  - config.example.yaml
  - scripts/room-indicator.test.cjs
tests:
  - internal/ws/compact_cli_test.go
  - scripts/browser/test_room_approval_card.py
  - internal/ws/codex_plan_test.go
  - internal/ws/codex_plan_fake_test.go
  - scripts/browser/test_room_visual_parity.py
  - internal/codex/app_server_question_test.go
  - internal/antigravity/compact_test.go
  - internal/quota/codex_cockpit_test.go
  - internal/codex/app_server_launch_windows_test.go
  - scripts/browser/test_codex_plan_ui.py
  - internal/server/start_helper_test.go
  - internal/server/password_race_test.go
  - internal/ws/operation_approval_test.go
  - internal/codex/app_server_job_linux_test.go
  - internal/server/workflow_guards_test.go
  - internal/ws/compact_test.go
  - internal/server/guest_test.go
  - internal/api/codex_mode_test.go
  - internal/codex/app_server_test.go
  - internal/server/room_queue_broadcast_test.go
  - internal/server/setup_save_test.go
  - internal/ws/owner_quiet_test.go
  - internal/codex/app_server_question_deadline_test.go
  - internal/codex/app_server_fake_test.go
  - internal/ws/owner_queue_sync_test.go
  - internal/codex/app_server_job_windows_test.go
  - scripts/browser/test_workroom_polish.py
  - internal/quota/codex_test.go
  - internal/config/password_replace_windows_test.go
  - internal/db/workflow_batch_delete_test.go
  - internal/db/session_category_test.go
  - scripts/browser/test_room_group_chat.py
  - internal/db/codex_mode_test.go
  - internal/config/password_migrate_test.go
  - internal/db/workflow_approval_fingerprint_test.go
  - internal/server/password_test.go
  - internal/mcp/workflow_guards_test.go
  - internal/ws/codex_mode_test.go
  - internal/server/room_queue_edit_test.go
  - internal/auth/session_test.go
  - scripts/browser/test_room_queue_notification.py
  - internal/config/password_change_test.go
  - internal/api/general_settings_delivery_test.go
  - docs/spec/codex-cli.md
  - internal/server/password_change_test.go
  - internal/db/codex_plan_test.go
  - internal/config/setup_test.go
  - internal/ws/queue_delivery_sync_test.go
  - internal/server/room_approval_test.go
  - internal/db/manual_unread_test.go
  - internal/ws/codex_plan_job_windows_test.go
  - internal/config/password_test.go
  - internal/ws/share_test.go
-->