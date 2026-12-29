# Plugins

English · [正體中文](plugins.md)

A plugin is a folder containing a program that runs in the background after the owner sends a message, and shows a piece of text above the input box.
The format is Claude Code's own [plugin](https://code.claude.com/docs/en/plugins-reference) and
[command hook](https://code.claude.com/docs/en/hooks) format, with no MINIAPP-specific fields.

If you only want to change the UI colours, a plugin can contain nothing but themes; see [Custom themes](#custom-themes).

MINIAPP runs plugins itself instead of going through the agent CLI, so they work in Claude, Codex, Cursor, Antigravity and Kiro ACP sessions alike.

> **A plugin has the permissions of the server's account and sees every message you send.** Only install and enable plugins you trust.
> The contents of an enabled plugin are not locked: any person or agent that can write to `plugins/` can change the program it runs.

## Built-in plugin: voice input

The entries under "內建外掛" (Built-in) at the top of Settings → 外掛 (Plugins) do not live in the `plugins/` folder. Their code is part of MINIAPP, so they cannot be installed, removed or shared separately.
Voice input is currently the only one. It does not use hooks, and a folder plugin with the same name does not affect it.

The rest of this document applies only to plugins you put in `plugins/` yourself. **Those plugins can only react after a message is sent. They cannot record audio, add buttons to the UI, or have their own settings page.**

- The switch only controls whether voice input can be used; it changes no other setting. While it is off, the server rejects every transcription request, and test recording in Settings is unavailable too.
- If the selected service is not usable yet (`agy` is not found, or no API key is set), the entry is marked "還沒設定好" (not set up yet) and no microphone appears in the input box.
- Your custom terms are sent to the service together with the recording. The context sentence is used by OpenRouter only, and not every model supports it.
- With Antigravity, each recording gets its own `agy` process and conversation, runs in an empty folder, refuses every permission request, and has its conversation deleted afterwards.
- For where recordings go and how API keys are stored, see [Privacy](../privacy.md#voice-input).

## Build a plugin in five minutes

1. In the server's working directory (the folder containing `config.yaml`), create `plugins/hello/hooks/hooks.json`:

   ```json
   {
     "hooks": {
       "UserPromptSubmit": [
         { "hooks": [
           { "type": "command", "command": "python", "args": ["${CLAUDE_PLUGIN_ROOT}/hello.py"], "timeout": 30 }
         ] }
       ]
     }
   }
   ```

   If your system only has `python3`, use that as the `command`.

2. Create `plugins/hello/hello.py`:

   ```python
   import json, sys

   data = json.loads(sys.stdin.buffer.read().decode("utf-8"))
   print(json.dumps({"systemMessage": f"You sent {len(data['prompt'])} characters"}))
   ```

3. Open Settings → Plugins (設定 → 外掛), turn on `hello`, and send a message in any session. The result appears above the input box.

Edits take effect on the next message; no restart needed. For a complete example, see [`docs/examples/plugins/english-coach/`](../examples/plugins/english-coach/).

## Folder structure

```
plugins/<name>/
  hooks/hooks.json              required, unless the plugin only has themes
  themes/<theme>.json           optional; UI themes
  .claude-plugin/plugin.json    optional; its description is shown in Settings
  (your program)
```

`<name>` may only contain lowercase letters, digits and `-`, up to 64 characters. Folders that don't match are ignored.

## Custom themes

1. Create `plugins/my-theme/themes/night.json`:

   ```json
   {
     "name": "Night",
     "base": "apple",
     "dark": {
       "background": "#10131c",
       "surface": "#1a1f2c",
       "text": "#eef1f8",
       "accent": "#f2a65a"
     }
   }
   ```

2. Pick "Night" under Settings → 外觀 (Appearance) → 風格 (Style). After editing the file, reopen that page or reload to see the change.

To install someone else's theme, put the whole folder in `plugins/`; to remove it, delete the folder. Themes do not need to be enabled on the 外掛 (Plugins) page. Each device remembers its own choice.
Two complete examples are in `docs/examples/plugins/theme-pack/`.

| Field | Content |
|---|---|
| `name` | Name shown in Settings, up to 40 characters; defaults to the file name |
| `base` | The style to build on: `default`, `apple` or `glass`. Defaults to `default` |
| `dark`, `light` | Colours for each mode. At least one is required; a missing mode keeps the look of the base style |
| `radius` | Optional, 0 to 28. Cards, dialogs and the input box use this value; buttons and fields use 60% of it. Round icons and status labels do not change |
| `opacity` | Optional, 0.3 to 1, `glass` only. Opacity of the header, sidebar and input box |

Colours allowed in `dark` and `light`, always written as `#rrggbb`:

| Colour | Used for |
|---|---|
| `background` (required) | Page background |
| `surface` (required) | Cards, sidebar, input box |
| `text` (required) | Text; secondary text, borders and greys are derived from it and the backgrounds |
| `accent` (required) | Primary buttons, links and selected states |
| `glow1`, `glow2`, `glow3` (optional) | The three glows behind liquid glass: top left, bottom right, top right |

- **Legibility comes first**: a theme is rejected if `text` has less than 7:1 contrast with the backgrounds. If `accent` is too bright, button fills are darkened and accent text is adjusted automatically.
- Dark backgrounds must be dark enough and light ones light enough. Status colours (warning, danger, running) and agent icon colours cannot be changed, so permission cards stay recognisable.
- A theme file is only read as colours and numbers. It cannot contain CSS, images or code. For finer changes, use the custom CSS field in Settings → 外觀 (Appearance).
- If a file has a mistake, the style setting lists the file and the reason. If the theme in use breaks, the last working version stays on screen.
- Theme file names follow the same rule as folder names: lowercase letters, digits and `-`.

## How plugins run

- **When**: the first time the server accepts a message, including messages sent while a task is running. The original text is sent right away, unchanged, without waiting for plugins.
- **Not triggered by**: guests, MCP, schedules, automatic resume after a quota reset, workroom wake-ups, background forwarding, shell commands, Telegram sessions, or messages with only attachments.
- **Replacement**: sending another message from the same chat view stops any plugin still running for the previous one. So does losing the connection.
- **Launch**: `command` is executed directly, without a shell, in the session's working directory. It must be an executable.
  That directory may be someone else's repo. If your plugin calls other programs, switch to its own folder first (`os.chdir`) or use full paths; otherwise Windows may run a file with the same name from that directory.
- **Placeholders**: `command` and `args` accept `${CLAUDE_PLUGIN_ROOT}` (the plugin folder) and `${CLAUDE_PROJECT_DIR}` (the session's working directory). Environment variables with the same names are also set.
- **`timeout`**: in seconds; default 30, maximum 120. On timeout the whole process tree is stopped.

### Input (UTF-8 JSON on stdin)

| Field | Content |
|---|---|
| `prompt` | The original message |
| `cwd` | The session's working directory |
| `session_id` | The MINIAPP session ID, not Claude's |
| `permission_mode` | The session's permission mode |
| `hook_event_name` | Always `UserPromptSubmit` |
| `transcript_path` | Always an empty string |

### Output

| Exit code and stdout | Result |
|---|---|
| 0, `{"systemMessage":"..."}` | Shows the text, up to 10,000 characters. Plain text; Markdown and HTML are not rendered |
| 0, with empty output, plain text, or no `systemMessage` | Shows nothing |
| 2, or `{"decision":"block","reason":"..."}` | Shows the reason with a notice (in Chinese) that the plugin asked to block the message but it was already sent |
| 2, with empty stdout and `No such file` or `can't open` in stderr | Treated as a missing program file: shows nothing; only logged |
| Any other exit code, timeout, failure to start, invalid JSON | Shows nothing; only logged |

The panel adjusts layout based on how lines start, and shows the text as is:

- Lines starting with `• ` or `- ` are laid out as a list. In `• Grammar: explanation`, a label of up to 8 characters with no spaces is aligned in its own column.
- A single line directly above a list is enlarged, which suits a headline or conclusion.

Only the first 64 KiB each of stdout and stderr are kept. The result goes only to the view that sent the message. It is not saved in the conversation, and the model never sees it.

## Differences from Claude Code

| | Claude Code | MINIAPP |
|---|---|---|
| Timing | By default, hooks finish before the message goes to the model | The message is already sent; hooks run in the background |
| Blocking or rewriting messages | Yes | No, so don't use plugins as a security check |
| Plain-text output, `additionalContext` | Added to the model's context | Ignored |
| Events | Many | `UserPromptSubmit` only |
| Hook types | `command`, `http` and others | `command` only, and `args` is required |
| `hooks` field in `plugin.json` | Supported | Not supported; use `hooks/hooks.json` |
| `${CLAUDE_PLUGIN_DATA}`, `${user_config.*}` | Supported | Not supported |
| Mods (`modules` in `hooks.json`) | Supported | Not supported; they must run inside the Claude Code engine |

If a plugin uses something unsupported, Settings lists each item. A plugin with no hook that can run cannot be enabled.

**Install a given plugin on one side only.** Claude sessions run on the `claude` CLI, so if the same plugin is also installed in Claude Code, it runs twice per message.
If your plugin calls `claude -p`, add `--setting-sources ""` so it doesn't trigger the user's own installed plugins.

## Debugging

- Failures leave a `[plugins] 執行失敗` entry in Settings → System & logs (設定 → 系統資源與日誌), with the plugin name and the reason. Message content and plugin output are not logged.
- Test directly in the plugin folder:

  ```
  echo {"prompt":"hello world"} | python hello.py
  ```

  This is for Windows Command Prompt. In PowerShell, macOS and Linux shells, quote the JSON: `echo '{"prompt":"hello world"}' | python hello.py`.

- Check the format with `claude plugin validate <folder>`.

## Where the code lives

`internal/plugins` (loading and running; themes in `theme.go`), `internal/static/js/core/skin.js` (applying themes), `internal/ws/conn_plugins.go` (triggering), `internal/api/plugins.go` (settings API),
`internal/static/js/chat/PluginPanel.js` (panel). For design rationale, see the Spectra change `claude-hook-plugins` (in Chinese).
