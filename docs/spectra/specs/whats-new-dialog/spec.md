# whats-new-dialog Specification

## Purpose

Tell the owner, once after an update, what changed and what needs their action.

## Requirements

### Requirement: The owner sees unseen release highlights once

After an update the system SHALL show the owner the highlights of every version newer than the last acknowledged one and not newer than the running one. After the owner closes the dialog it MUST NOT appear again for those versions on any device.

#### Scenario: Skipping versions

- **GIVEN** highlights exist for 0.35.0 and 0.36.0 and the last acknowledged version is 0.34.0
- **WHEN** the owner opens version 0.36.0
- **THEN** the items of both versions are listed

##### Example: which versions show

| Last acknowledged | Running | Shown |
| --- | --- | --- |
| 0.34.0 | 0.36.0 | 0.36.0, 0.35.0 |
| 0.35.0 | 0.36.0 | 0.36.0 |
| 0.36.0 | 0.36.0 | none |
| 0.9.0 | 0.10.0 | 0.10.0 |

---
### Requirement: Fresh installations see nothing

With no acknowledged version and no existing session the system SHALL record the running version without showing the dialog. With no acknowledged version but existing sessions it SHALL show the highlights up to the running version.

#### Scenario: First start of a new installation

- **WHEN** a database has no sessions and no acknowledged version
- **THEN** no dialog is shown

---
### Requirement: Only the owner gets the dialog

The system MUST NOT serve highlights to share guests or let them acknowledge a version.

#### Scenario: Guest opens a share link

- **WHEN** a guest requests the highlights
- **THEN** the request is refused
