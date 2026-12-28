# Privacy and data transfers

**Initial disclosure, 2026-11-30.** The released-behavior baseline is [v0.25.0](https://github.com/jerry12122/Claude-Code-Mini-App/releases/tag/v0.25.0), commit `e415ba8b3210ea8762ca42b3e36518a468b81534`. The password-storage candidate described below is not part of that release. This document adds no product controls or installation consent screen.

MiniApp runs on a host controlled by its operator. It stores application data locally and can send data through agents, tools and network services. Local hosting does not mean that prompts or other information always remain on that host. Operators exposing an instance to other people must explain their configuration and access practices to those users.

## Local storage and access

| Data | Local handling |
|---|---|
| Sessions and conversations | SQLite stores session/work-directory information, message history and application state, including queues, Room jobs and read/input receipts. Attachments are stored locally as files. |
| Configuration and credentials | The configuration can contain web-authentication settings, Telegram bot/client credentials and an MCP service token. Provider CLIs also maintain their own credentials/session files; quota fetchers can read supported provider credentials locally. Do not publish these files. |
| Telegram client session | If enabled, the MTProto client keeps authorization/session material in its configured session file, separate from ordinary message history. |
| Logs | Operational/error logs can contain paths, command or message context and diagnostic details. A setup URL logged during first-run configuration can include a one-time credential. Review and redact logs before sharing them. This document does not promise that all logs are free of sensitive data. |
| Browser/WebView state | Browser storage holds UI state, drafts and update-check cache as applicable. Web login tokens are stored in localStorage; guest and Telegram session tokens use sessionStorage. Treat these tokens as credentials. The installed desktop also has a WebView2 profile. Other people or software with access to these storage locations may be able to read their contents. |

For the installed Windows desktop, configuration, database, logs and attachments use `%LOCALAPPDATA%\ClaudeMiniApp\data`; its WebView2 profile is in the `webview2` subdirectory. Portable/server locations depend on the launch directory and configuration. See [installation and data migration](getting-started.md#portable-to-installed-migration).

### Web password: released version versus candidate

In **public v0.25.0**, `web.password` is stored as a plaintext configuration value. Do not treat that configuration or its backups as encrypted secret storage.

An **unreleased, uncommitted candidate** replaces web-password storage with a bcrypt `web.password_hash` and adds migration/password-change handling. It is not a claim about the v0.25.0 download, and a local draft is not evidence that your installed app has migrated. This candidate concerns the web password; it does not turn Telegram bot tokens, MCP tokens, provider credentials, database contents or logs into bcrypt hashes or encrypt all application data.

## Network transfers and existing choices

| Feature and trigger | Destination and data involved | Existing controls and limits |
|---|---|---|
| Agent work: sending/queuing a message, or continuing approved work | The selected local CLI/ACP agent receives prompts, attachment references and permitted work context. That program may send prompts, files and tool context to its configured AI service or other endpoints. | Choose the agent/provider and its settings; restrict permission modes and enabled tools. A queued or automated continuation need not require another manual click. Provider/CLI settings determine further processing. |
| Voice input: recording with the microphone (off by default) | The recording and your custom terms go to the one speech-to-text service you selected. See [Voice input](#voice-input). | Owner only. Turn it off, or change the service, under Settings → 外掛 (Plugins). MiniApp never switches to another service on its own. |
| MCP, skills and direct shell | Enabled tools and instructions can read files, run local commands or communicate with configured MCP/tool endpoints. These capabilities can expose work data to additional services. | Leave unneeded MCP/shell capabilities disabled and limit access/permissions. An MCP token permits session control. A permission-bypass mode broadens what the agent can do; it is not a privacy guarantee. |
| Telegram Mini App, client and notifications | Configured Telegram services receive messaging/authentication data. Task notifications can include session/outcome information, error previews and, depending on notification settings, prompt previews. If "answer permissions from Telegram" is turned on (off by default), permission notifications also contain the full tool call, such as commands and file contents, and stay in the chat history. Sharing grants the chosen guest role access to session data through the instance. | Telegram/client use is optional; leave it disabled when not needed. Select notification options, including prompt inclusion, and restrict sharing/access. A shared session is not private from the people allowed to view it. |
| Background quota lookup | Normal startup warms the quota cache across supported providers. Refreshes can also follow agent work or a manual request. Fetchers use supported local credentials/CLIs and may contact provider usage APIs, including Anthropic and Cursor endpoints. | This can happen before a new chat is sent. There is no documented global privacy switch for startup quota warmup in this baseline. A queue quota guard is not a switch that disables those lookups. Manage provider authorization or host network access if those requests are unwanted. |
| Version checks and updates | Desktop startup/hourly checks and web-page visibility/focus/hourly checks contact GitHub for release metadata. Update downloads contact release-download endpoints. These requests expose ordinary network/HTTP metadata; the inspected browser check omits application credentials and referrer information. | Checks are automatic; downloads and restart/apply are separately confirmed. The web check has no documented per-feature off switch in this baseline. Do not infer that a version GET uploads chat content. |
| Mermaid diagrams | Rendering a diagram can load executable JavaScript from `cdn.jsdelivr.net` using a moving `mermaid@11` URL. | This is on-demand, not a bundled startup script. The inspected loader does not show diagram text being uploaded, but the CDN sees the script request. There is no documented in-app CDN opt-out; avoid that content or use host/browser network controls if necessary. |
| WebView2 prerequisite | When Setup detects no Runtime, it runs its bundled Microsoft bootstrapper, which downloads the Runtime from Microsoft. Microsoft software has its own data-handling and update behavior. | Setup needs network access in that case. A compatible Runtime can be installed separately first. This document does not create a new installer opt-out or consent page. |

### Voice input

Voice input is not part of the v0.25.0 baseline. While it is on, starting a recording can start the selected service's local CLI, and finishing one sends the audio out:

| Service | Where the recording goes | Data use |
|---|---|---|
| Antigravity subscription | Google, through the unmodified `agy` CLI on your server and the login it already holds. MiniApp does not read that login. | Uses your Antigravity quota. With personal accounts, data may be used to improve products and may be reviewed by people; you can turn this off in Antigravity's own settings. |
| Gemini API | Google's Gemini API, with a request not to store the interaction. | On the free tier, data is used to improve Google's products and may be reviewed by people. Check the terms for paid use. |
| OpenRouter | OpenRouter, which forwards it to the provider of the model you picked. For models that support it, your context sentence is sent as well. | Billed per use. OpenRouter's and that provider's policies both apply. |

- **MiniApp does not keep recordings.** The server holds the audio in memory only and writes neither the audio nor the transcript to disk, the database or the logs. Logs record the service, model, duration, size and result. After a failure, the recording stays in the browser's memory until you retry or discard it, or close the page.
- `agy` itself saves each conversation, including the audio, on the server. MiniApp deletes the conversation it created after each recording. If deletion fails twice, the log records the conversation ID so you can remove it yourself.
- A transcript inserted into the input box becomes an ordinary draft in browser storage, and an ordinary message once you send it.
- **API keys for Gemini and OpenRouter are stored in plaintext in the local SQLite database**, so software running under the same account, including agents, may be able to read them. Set a spending limit at the provider. MiniApp shows only whether a key is set and its last four characters, and does not log it.

There is no single documented MiniApp switch that disables every network path above. Network restrictions outside MiniApp can also prevent features from working. This source-based inventory is not a proof that every possible CLI, tool, remote script or third-party runtime is free of telemetry.

The [SignPath terms](https://signpath.org/terms) require additional privacy disclosure during installation and disable options when software transfers collected user data to systems not specified by the user. Whether each automatic flow meets that condition, and which additional controls are needed, remains to be confirmed. The current installer does not display this privacy document or provide a newly added set of privacy choices.

## Third-party policies

Use the policies and contracts applicable to the actual service, account, region and product you select. A consumer privacy page alone does not establish API/business retention or training terms.

- AI/provider starting points: [Anthropic](https://www.anthropic.com/legal/privacy), [OpenAI](https://openai.com/policies/privacy-policy/), [Cursor](https://cursor.com/privacy), [AWS](https://aws.amazon.com/privacy/) for Kiro-related services, and [Google](https://policies.google.com/privacy) for Antigravity-related services. Verify the exact CLI/service terms; custom providers and MCP servers have their own policies, which this inventory has not verified.
- [Telegram privacy policy](https://telegram.org/privacy) for configured Telegram services.
- [GitHub privacy statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement) for release checks/downloads; [jsDelivr policy entry](https://www.jsdelivr.com/terms/privacy-policy) for the diagram loader. The latter is a dynamically loaded policy page; its full current text was not verified for this inventory.
- [Microsoft privacy statement](https://privacy.microsoft.com/en-us/privacystatement) and [WebView2 distribution documentation](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution) for the prerequisite/runtime. These links do not settle the Foundation's System Libraries exception.

## Retention, removal and reporting

Uninstalling the Windows app **retains its separate data directory**, including the WebView2 profile. Operators are responsible for backups and deliberate removal of data they no longer need. Provider CLI storage, Telegram-held data, remote service retention and backups are separate from removing MiniApp. There is no general automatic deletion deadline promised here, and deleting a local file is not a guarantee of secure erasure from disks, backups or third parties.

Finish active work and quit the desktop from its tray before maintenance. Follow the existing [upgrade/uninstall guidance](getting-started.md#portable-to-installed-migration); do not remove a shared Microsoft Runtime blindly.

Report security concerns through [SECURITY.md](../SECURITY.md#reporting-a-vulnerability). See also the [Code signing policy](code-signing-policy.md) and [third-party dependency inventory](third-party-dependencies.md).
