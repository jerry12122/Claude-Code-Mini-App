# Code signing policy

**Draft — application preparation, 2026-11-30.** A SignPath Foundation application has not been submitted or approved, and SignPath signing is not enabled. This document is a proposed policy, not a statement of compliance or sponsorship.

## Current release

The public [v0.25.0 release](https://github.com/jerry12122/Claude-Code-Mini-App/releases/tag/v0.25.0) was built from commit `e415ba8b3210ea8762ca42b3e36518a468b81534`. Its Windows desktop EXE and Setup are unsigned; the Windows server EXE in the ZIP has no Authenticode certificate table. Published checksums and the corresponding public build help identify those files; a checksum alone does not authenticate a publisher.

No signing claim in this draft changes the status of an existing download. SignPath's required attribution will be added only after approval and activation of the service. There is currently no SignPath sponsorship or signed-release badge.

## Proposed scope — owner confirmation required

| Artifact | Current evidence | Proposed treatment |
|---|---|---|
| MiniApp Windows desktop EXE | Own build; product/version resources exist | Candidate for signing |
| MiniApp Windows server EXE | Own build; product/version resources absent in v0.25.0 | Candidate only after adding and enforcing those resources |
| MiniApp Setup EXE | Own installer script using Inno Setup; product/version resources exist | Candidate after dependency and installer-engine scope is confirmed |
| Generated uninstaller | Separate executable produced by Inno Setup | Scope and signing method remain to be confirmed; signing Setup does not establish that the uninstaller is signed |

This table does not select the final application scope. Microsoft WebView2 bootstrapper/runtime binaries, the Inno compiler, user-installed agent CLIs and other upstream standalone binaries must not be re-signed as MiniApp's own software. Preserve upstream signatures and notices. The [dependency inventory](third-party-dependencies.md) records the unresolved WebView2 and Inno questions; it does not declare either component forbidden or accepted by the Foundation.

## Responsibilities and approval

| Role | Responsibility | Named appointment |
|---|---|---|
| Authors | Trusted people authorized to change project source and build scripts | Pending project-owner confirmation |
| Reviewers | Team members who review contributions from people without trusted commit access, including build/CI changes | Pending project-owner confirmation |
| Approvers | Trusted human team members who approve each release's signing requests | Pending project-owner confirmation |

A repository-owner label does not appoint a signing approver. AI agents and automated workers are not human approvers. This draft does not invent a fixed two-reviewer requirement.

Before activation, record the named people or public team links and obtain confirmation that all team members use MFA for GitHub and SignPath access. MFA status has not been checked by this document. External contributions must receive member review, and each release's signing requests must receive explicit human approval. These are proposed requirements; the signing approval mechanism is not configured yet.

## Proposed build and verification process

Keep a verifiable connection from source commit to the GitHub-hosted build and its artifacts. The existing [release workflow](../.github/workflows/release.yml) builds on a GitHub-hosted Windows runner, checks the version and existing quality gates, and publishes checksums. It does not currently upload unsigned Actions artifacts for SignPath or request signatures.

After approval, configure the trusted build connector, artifact allowlist and product-name/version restrictions. Upload the unsigned GitHub Actions artifact before requesting a signature. Sign the selected own inner executables, package the signed payloads, then sign the selected outer installer. Resolve uninstaller handling separately. Recompute checksums from the final signed files; verify the expected signer, certificate chain and timestamp, alongside the existing ZIP/desktop equality and release/installer checks. Do not repackage after calculating the final checksums.

A valid signature identifies a publisher and protects the signed bytes; it is not a guarantee that software is safe or that SmartScreen warnings will disappear immediately.

## Related policies

- [Privacy and data transfers](privacy.md)
- [Third-party dependencies and distribution boundaries](third-party-dependencies.md)
- [Security reporting](../SECURITY.md#reporting-a-vulnerability)
- [SignPath Foundation terms](https://signpath.org/terms) and [GitHub connector requirements](https://docs.signpath.io/trusted-build-systems/github)

Named roles, MFA confirmation, Foundation decisions on dependency scope, and the signing integration remain outstanding. Publishing this draft does not complete those steps.
