# MiniApp

> A self-hosted **multi-agent console** for Claude Code, Cursor Agent, Codex, Kiro ACP and Antigravity. Run and supervise all your coding agents in one place — from a desktop window, any browser, or a Telegram Mini App on your phone. **One Go binary**, no separate frontend build.

[![Version](https://img.shields.io/badge/version-0.36.1-blue)](#) [![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE) [![Go](https://img.shields.io/badge/Go-1.26.11+-00ADD8?logo=go&logoColor=white)](#)

[繁體中文](README.zh-TW.md)

![MiniApp: split view with Claude and Codex sessions, tab groups, unread badges, and sessions for Claude, Cursor, Codex, Kiro and Antigravity grouped by project](docs/images/split-view.png)

<sub>Demo data on a throwaway instance. The UI is shown in Traditional Chinese.</sub>

Your agents keep running on the machine where your code lives; this app is the console in front of them. Each conversation is a **session** bound to a `work_dir`, an agent, and a permission mode, so you can juggle several agents across several projects, see which ones are working or waiting for approval, and step in from wherever you are.

| Way in | For | Auth |
|---|---|---|
| 🖥️ **Desktop window** (Windows) | Daily use at your PC — session tabs and split view, tray icon, Ctrl+P switcher | same web password as the browser |
| 🌐 **Browser** | Any device on your LAN, or remote through a reverse proxy / tunnel | web password (restricted to `web.allowed_cidrs`) |
| 📱 **Telegram Mini App** | Away from your desk — phone push on errors, approvals on the go | Telegram `initData` + allowlist |

All three talk to the same server and see the same sessions in real time.

## 🚀 Quick Start

1. Download from [Releases](https://github.com/jerry12122/Claude-Code-Mini-App/releases/latest). For Windows x64 desktop, use `claude-miniapp-<tag>-windows-amd64-setup.exe` (recommended, current-user installation without administrator rights). ZIP remains available for portable desktop or Windows server; Linux uses the tar.gz archive.
2. Launch the installed desktop from the Start menu, or extract the whole portable/server archive and run `claude-miniapp-desktop.exe` (Windows desktop) or `claude-miniapp` (Linux server). For server builds, open <http://127.0.0.1:8080>.
3. Follow the first-run wizard in your browser or desktop window to set a password and detect available CLI agents.

Detailed walkthrough: [Getting started from scratch](docs/getting-started.md) · [Telegram remote setup](docs/getting-started.md#6-optional-open-from-telegram) · [Troubleshooting](docs/getting-started.md#troubleshooting)

Custom PM workflows: [PM skill authoring guide (繁體中文)](docs/examples/miniapp-pm-example/references/authoring-guide.md) · [Editable SKILL.md example](docs/examples/miniapp-pm-example/SKILL.md).

Installed data lives in `%LOCALAPPDATA%\ClaudeMiniApp\data` and survives uninstall. Existing portable users: follow [manual migration and upgrade precautions](docs/getting-started.md#portable-to-installed-migration) before first launch. The separate desktop update EXE is for the in-app updater.

## ✨ Features

- **Multi-agent** — Claude Code, Cursor Agent, Codex, Kiro ACP and Antigravity, chosen per session. Tool approvals show the full command or file content before you allow them
- **Live chat** — WebSocket streaming with Markdown, syntax-highlighted code and one-click copy; multiple tabs stay in sync
- **Sessions** — each bound to a `work_dir` and permission mode, with real-time unread and needs-approval badges, a Ctrl/Cmd+P quick switcher, and account-usage progress bars in the header
- **Git controls** — inline branch, sync and text-change badges; select the branch to switch, or open Git for Pull/Push. Uses the server host's Git credentials; pull is fast-forward only and push never forces. Writes require all sessions in that directory to be idle; external CLI activity is not tracked
- **Tabs & split view** (desktop, ≥1024px) — open sessions as tabs, split into two groups, drag a session from the sidebar (or a tab) to place it; `Ctrl+\` splits or merges. Model, effort and permission mode sit in the input bar
- **Message queue** — messages sent while a task runs are queued, survive restarts, and pause on failure or interrupt
- **Attachments** — paste or drag & drop images and files; the agent gets them by path, stored outside your `work_dir`
- **Temporary sharing** — link + 6-digit PIN + nickname, default 1 hour; guests join as read-only `viewer` or full-access `editor`
- **MCP server** — let other agents operate sessions, read history and query activity; `ask_session` has a hop limit against agent-to-agent loops
- **Desktop auto-update** (Windows) — in-app release check and one-click upgrade with task busy-guard ([details](docs/features.md#desktop-auto-update))
- **Start at sign-in** (Windows desktop) — optional setting that launches the app in the tray after login ([details](docs/features.md#start-at-sign-in))
- **Shell & logs** — optional shell in `work_dir` (off by default) and a live server-log viewer in Settings → System & logs

Legacy Kiro CLI (`kiro` / `--no-interactive`) is no longer supported. Existing sessions remain read-only; create new sessions with Kiro ACP.

Every feature in detail: [docs/features.md](docs/features.md).

## 🤔 Why this?

| | SSH + tmux | Generic Telegram bot | **This app** |
|---|---|---|---|
| Multiple agents, one view | One terminal each | One bot, one tool | Claude / Cursor / Codex / Kiro ACP / Antigravity side by side |
| Session state | Manual | Usually none | Persisted, with unread and approval badges |
| Collaboration | Share a terminal | None | Temporary PIN link, viewer / editor |
| Agent-to-agent | You wire it | None | Built-in MCP server (`ask_session`) |

## 🏗️ Architecture

```
Desktop window · Browser · Telegram Mini App · Share guests
        ↕ WebSocket / REST          MCP clients ↔ POST /mcp
┌─────────────────────────────────┐
│   Go binary (Fiber + SQLite)    │
│   Sessions · queue · sharing    │
│   spawn CLI per message (no PTY)│
│   QuotaService (cached fetch)   │
└────────────────┬────────────────┘
                 ↓
  claude · cursor-agent · codex · kiro-cli (ACP) · agy
```

Each user message spawns a short-lived subprocess. Details: [`docs/spec/plan.md`](docs/spec/plan.md), [`docs/spec/headless.md`](docs/spec/headless.md).

## 🔒 Security

Designed for local and trusted network environments. Sensitive capabilities (direct host shell, web sharing, and MCP server) are opt-in and disabled by default. Never run with `no_auth: true` over public networks. Details & allowlist: [`docs/features.md`](docs/features.md) · [`docs/spec/shell-allowlist-schema.md`](docs/spec/shell-allowlist-schema.md).

## 🌐 Browser support

| Browser | Minimum |
|---|---|
| Chrome / Edge / Android WebView (incl. Telegram for Android) | 111 |
| Safari / iOS (incl. Telegram for iOS) | 15.6 |
| Firefox | 121 |
| Desktop app (WebView2) | always current |

Older versions are not supported and may render without colors or with broken dialogs. Details: [`CLAUDE.md`](CLAUDE.md#瀏覽器支援政策-browser-support).

## 📚 Documentation

| Topic | Path |
|---|---|
| Install, sign in, and get your first reply | [`docs/getting-started.md`](docs/getting-started.md) |
| All features in detail | [`docs/features.md`](docs/features.md) |
| Build your own plugin | [`docs/spec/plugins.en.md`](docs/spec/plugins.en.md) |
| Code signing policy (draft; signing not enabled) | [`docs/code-signing-policy.md`](docs/code-signing-policy.md) |
| Privacy and data transfers | [`docs/privacy.md`](docs/privacy.md) |
| Third-party dependencies and distribution scope | [`docs/third-party-dependencies.md`](docs/third-party-dependencies.md) |
| Spec & API / WebSocket | [`docs/spec/plan.md`](docs/spec/plan.md) |
| Config reference | [`config.example.yaml`](config.example.yaml) |
| Claude / Cursor / Codex / Kiro / Antigravity CLI | [`docs/spec/`](docs/spec/) |

## Testing

This project is tested with BrowserStack.

## License

MIT
