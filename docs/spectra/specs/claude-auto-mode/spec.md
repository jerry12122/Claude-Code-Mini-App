# claude-auto-mode Specification

## Purpose

Let a Claude session use Claude Code's auto permission mode, where a classifier reviews actions, without implying it is a sandbox.

## Requirements

### Requirement: Claude sessions can select auto mode

The system SHALL accept `auto` as a permission mode for Claude sessions only and pass it to the CLI as `--permission-mode auto`.

#### Scenario: Claude session runs in auto mode

- **GIVEN** a Claude session with permission mode `auto`
- **WHEN** a turn starts
- **THEN** the CLI arguments contain `--permission-mode auto`

##### Example: modes by agent

| Agent | Requested | Stored |
| --- | --- | --- |
| claude | auto | auto |
| cursor | auto | default |
| codex | auto | default |

---
### Requirement: The interface states the limits of auto mode

When auto mode is selected the interface SHALL state that it is not a sandbox and that file changes inside the work directory are not reviewed.

#### Scenario: Selecting auto shows the warning

- **WHEN** the user selects auto mode
- **THEN** the warning text is visible

---
### Requirement: Blocked actions are visible and every offered button works

When the classifier blocks an action the system SHALL show the blocked action. The system MUST NOT offer an approval button that cannot unblock it.

#### Scenario: Classifier blocks a command

- **WHEN** a turn ends with a permission denial in auto mode
- **THEN** the user sees the blocked tool and its input

---
### Requirement: The owner can rerun a blocked turn without review

In auto mode the system SHALL offer the session owner a rerun of the blocked turn with permission checks skipped, after an explicit confirmation. The override MUST apply to that turn only and MUST NOT be available to guests or to agents answering permission requests.

#### Scenario: Owner confirms the rerun

- **WHEN** the owner confirms the rerun
- **THEN** that turn runs with `bypassPermissions` and the stored mode stays `auto`

---
### Requirement: Task permission is capped by the manager

A task created by a manager SHALL NOT receive a permission mode ranked above the manager's mode, with `auto` ranked above `acceptEdits` and below `bypassPermissions`.

#### Scenario: Default manager requests an auto task

- **GIVEN** a manager session in `default` mode
- **WHEN** it creates a task requesting `auto`
- **THEN** the task mode is `default`

##### Example: caps

| Manager | Requested | Task mode |
| --- | --- | --- |
| acceptEdits | auto | acceptEdits |
| auto | acceptEdits | acceptEdits |
| auto | bypassPermissions | auto |
| bypassPermissions | auto | auto |
