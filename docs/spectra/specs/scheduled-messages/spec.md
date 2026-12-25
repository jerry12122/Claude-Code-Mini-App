# scheduled-messages Specification

## Purpose

Scheduled messages let the owner have the server send a fixed prompt to an existing chat session at set times, so recurring agent work runs without a person sending it by hand.

## Requirements

### Requirement: Owner manages schedules

The system SHALL let the owner create, list, edit, disable and delete schedules bound to an existing chat session. It MUST reject a blank prompt, an interval below 15 minutes, a one-time value in the past, and sessions in shell, Telegram or Codex question mode. Guest share tokens MUST NOT access schedules. Deleting a session SHALL delete its schedules.

#### Scenario: Interval below the minimum is rejected

- **WHEN** the owner creates an interval schedule of 14 minutes
- **THEN** the request fails with status 400 and no schedule is stored

#### Scenario: Guest is refused

- **WHEN** a guest share token requests the schedule list
- **THEN** the request is refused and no schedule data is returned


<!-- @trace
source: scheduled-messages
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Next run time uses server local time

The system SHALL compute the next run of once, daily, weekly and every-N-minutes schedules in the server local time zone.

#### Scenario: Weekly schedule wraps to the following week

- **WHEN** the next run is computed
- **THEN** it is the first selected weekday and time strictly after the current time

##### Example: Monday and Friday at 09:00

| Now | Next run |
| --- | --- |
| Monday 08:59 | Monday 09:00 |
| Monday 09:00 | Friday 09:00 |
| Friday 10:00 | next Monday 09:00 |


<!-- @trace
source: scheduled-messages
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Due schedules run at most once

The system SHALL advance the next run time before sending the prompt, and MUST run at most one catch-up for any number of runs missed while it was not running.

#### Scenario: Server was off for three days

- **WHEN** a daily schedule missed three runs and the server starts
- **THEN** the prompt is sent once and the next run is the next future occurrence

#### Scenario: Restart after a run

- **WHEN** the server restarts right after a schedule ran
- **THEN** the same occurrence is not sent again


<!-- @trace
source: scheduled-messages
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Busy or guarded sessions are skipped

The system SHALL skip an occurrence without sending or queueing anything when the session is not idle, has queued messages, is blocked by the quota guard, or a desktop update holds work admission. It MUST record the reason, and a skip MUST NOT count as a failure.

#### Scenario: Previous run still awaiting permission

- **WHEN** a schedule is due and its session is waiting for permission
- **THEN** no message is added and the last result records that the session was busy


<!-- @trace
source: scheduled-messages
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Scheduled runs keep session permissions

A scheduled run SHALL use the permission mode of the session and MUST NOT approve any permission request automatically.

#### Scenario: Run needs permission

- **WHEN** a scheduled run is denied a tool in default mode
- **THEN** the session waits for confirmation and the existing confirmation notification is sent


<!-- @trace
source: scheduled-messages
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Fresh context keeps history

When a schedule has fresh context enabled, the system SHALL clear the provider resume identifier before the run and MUST keep the session messages and queue.

#### Scenario: Fresh context run

- **WHEN** a fresh-context schedule runs in a session with earlier messages
- **THEN** the agent starts without the earlier conversation and the earlier messages remain visible


<!-- @trace
source: scheduled-messages
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->

---
### Requirement: Repeated failures disable a schedule

The system SHALL disable a schedule after three consecutive failed runs, and re-enabling it SHALL reset the failure count.

#### Scenario: Third consecutive failure

- **WHEN** the third run in a row ends in an error
- **THEN** the schedule is disabled and its last result shows the failure

<!-- @trace
source: scheduled-messages
updated: 2026-12-25
code:
  - cmd/desktop/desktop_windows_amd64.syso
-->