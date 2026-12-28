# Third-party dependencies and distribution scope

**Initial inventory, 2026-11-30.** The baseline is public [v0.25.0](https://github.com/jerry12122/Claude-Code-Mini-App/releases/tag/v0.25.0), commit `e415ba8b3210ea8762ca42b3e36518a468b81534`. This is not a complete per-artifact SBOM, transitive-license audit or Foundation acceptance decision. The project's [MIT license](../LICENSE) does not replace third-party licenses.

## Delivery boundaries

| Component / version or source | Distribution scope | License evidence and remaining work |
|---|---|---|
| MiniApp desktop and server | Own compiled EXEs in the Windows ZIP; desktop also available separately and in Setup | Own source is MIT; linked code and embedded assets retain their respective obligations. See the proposed [signing scope](code-signing-policy.md#proposed-scope--owner-confirmation-required). |
| Wails `v3.0.0-beta.26` | Linked into the desktop | [Pinned Wails MIT license](https://github.com/wailsapp/wails/blob/v3.0.0-beta.26/v3/LICENSE). Its internal Go WebView loader is an ISC-licensed port of OpenWebView2Loader: [source and license](https://github.com/wailsapp/wails/tree/v3.0.0-beta.26/v3/internal/webview2/webviewloader). Do not infer that this loader is a bundled Microsoft DLL. |
| Microsoft Evergreen WebView2 bootstrapper | **Actually embedded in Setup** as `MicrosoftEdgeWebview2Setup.exe`; extracted/run if needed | [Download/signature validation script](../scripts/release/prepare-webview2.ps1) and [installer payload](../scripts/release/windows-installer.iss). The build validates Microsoft's Authenticode signature. The exact downloaded version/hash is not pinned by that source script. Preserve Microsoft's signature; do not re-sign it as MiniApp. Microsoft redistribution terms and the Foundation's System Libraries exception need confirmation. |
| Microsoft WebView2 Evergreen Runtime | Existing system prerequisite or downloaded/installed separately by the bootstrapper; not a bundled Fixed Version Runtime | [Microsoft distribution documentation](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution). This is distinct from the bundled bootstrapper. Do not assume that the project's MIT license covers it or that the Foundation exception has been granted. |
| Inno Setup `6.7.1` | ISCC is a CI build tool; generated Setup/uninstaller contain installer-engine code | [Pinned source license](https://github.com/jrsoftware/issrc/blob/is-6_7_1/license.txt) permits use and redistribution subject to its conditions. The [release workflow](../.github/workflows/release.yml) pins the compiler download and hash. OSI/Foundation acceptance of this particular license and generated-product scope is unconfirmed, not a finding that use is prohibited or that the tool must be replaced. Preserve upstream notices. |
| Generated Inno uninstaller | Separate executable created by the installer engine | [SignedUninstaller documentation](https://jrsoftware.org/inno-setup/documentation/topic_setup_signeduninstaller.htm). An outer Setup signature does not establish an uninstaller signature. Confirm scope and signing method before enabling signing; do not submit ISCC as an own binary. |
| OpenCC dictionaries `ver.1.4.2` | Three unmodified data files embedded in the desktop and server EXEs, used to convert voice-input transcripts to Traditional Chinese | Apache-2.0: [license text](../internal/stt/opencc/LICENSE) and [source record](../internal/stt/opencc/README.md). The OpenCC program itself is not included. |
| Agent CLIs: Claude, Codex, Cursor, Kiro ACP, Antigravity | User-installed external programs; not bundled in MiniApp's EXE/ZIP/Setup payload | Their versions, licenses and service terms depend on the operator's installation. Invoking proprietary software or a cloud model is different from redistributing its executable. See [privacy](privacy.md). |
| Go, Python, Node, MinGW and other build tooling | Build/development tools, not automatically release payloads | Keep tool licensing separate from any generated/embedded code it contributes. This inventory does not assert that all tools or system components are covered by MiniApp's license. |

## Vendored frontend assets

These files are served locally and embedded/copied into production distributions. The repository's [SOURCES.md](../internal/static/js/vendor/SOURCES.md), [THIRD_PARTY_NOTICES.txt](../internal/static/js/vendor/THIRD_PARTY_NOTICES.txt) and [DOMPurify.LICENSE](../internal/static/js/vendor/DOMPurify.LICENSE) provide provenance and license texts. Preserve required copyright/license notices when packaging or updating assets.

| Component | Recorded version / exact bytes | License evidence / scope |
|---|---|---|
| React and React DOM | `18.3.1` | MIT texts in THIRD_PARTY_NOTICES; bundled scripts |
| Tailwind | `3.4.17` | MIT text in THIRD_PARTY_NOTICES; generated static CSS is the default, with local browser-JIT script used when `CMA_TAILWIND_JIT=1` |
| Marked | `15.0.12` | MIT text in THIRD_PARTY_NOTICES; bundled script |
| DOMPurify | `3.4.17` as recorded in SOURCES | Apache-2.0 / MPL-2.0 alternatives in DOMPurify.LICENSE; bundled script. Confirm the applicable alternative and required notices for distribution. |
| highlight.js and styles | `11.9.0` | BSD-3-Clause text in THIRD_PARTY_NOTICES |
| Manrope / JetBrains Mono fonts | Fontsource packages `5.2.8` / `5.2.8` | SIL OFL 1.1 texts in THIRD_PARTY_NOTICES; bundled font files |
| Telegram Web Apps SDK | Downloaded `2026-11-05`; SHA-256 `124bdff7ba3fe86c8ba5143467afec21e020405e74abdb92cfdda6c0ee3b5908` | [Exact vendored file](../internal/static/js/vendor/telegram-web-app.js), sourced from [Telegram's SDK URL](https://telegram.org/js/telegram-web-app.js). **TODO: establish the license grant for these exact bytes.** The recorded URL alone is not a license; do not substitute a license from another Telegram SDK project. |
| Mermaid via jsDelivr | Runtime URL resolves moving `mermaid@11`, not a pinned vendored file | [Loader source](../internal/static/js/chat/MermaidBlock.js). On-demand external executable script, not a bundled startup dependency. Resolve the exact delivered version/license before treating its inventory as complete; service data handling is separate from code licensing. |

The Telegram SDK hash identifies the baseline's local file; the upstream URL can change. Recorded versions/notices for other assets have not all been matched byte-for-byte against upstream sources in this inventory.

## Direct Go modules

The baseline [go.mod](../go.mod) declares **18 direct and 64 indirect modules**. The following direct versions and root license texts were checked against existing versioned module-cache evidence. The links lead to versioned public module/license references; actual linked packages vary between desktop/server and build tags. This table is not proof that every declared module is linked or that all transitive/generated-code notices are complete.

| Module / public version reference | Version | Root license evidence |
|---|---|---|
| [github.com/evanw/esbuild](https://pkg.go.dev/github.com/evanw/esbuild@v0.28.2?tab=licenses) | `v0.28.2` | MIT |
| [github.com/fasthttp/websocket](https://pkg.go.dev/github.com/fasthttp/websocket@v1.5.8?tab=licenses) | `v1.5.8` | BSD-3-Clause |
| [github.com/gofiber/contrib/websocket](https://pkg.go.dev/github.com/gofiber/contrib/websocket@v1.3.4?tab=licenses) | `v1.3.4` | MIT |
| [github.com/gofiber/fiber/v2](https://pkg.go.dev/github.com/gofiber/fiber/v2@v2.52.12?tab=licenses) | `v2.52.12` | MIT |
| [github.com/google/jsonschema-go](https://pkg.go.dev/github.com/google/jsonschema-go@v0.4.3?tab=licenses) | `v0.4.3` | MIT |
| [github.com/google/uuid](https://pkg.go.dev/github.com/google/uuid@v1.6.0?tab=licenses) | `v1.6.0` | BSD-3-Clause |
| [github.com/gotd/td](https://pkg.go.dev/github.com/gotd/td@v0.162.0?tab=licenses) | `v0.162.0` | MIT |
| [github.com/modelcontextprotocol/go-sdk](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk@v1.7.0?tab=licenses) | `v1.7.0` | Root LICENSE describes an MIT-to-Apache-2.0 transition and file-specific treatment; documentation has separate terms. Retain the actual texts. |
| [github.com/spf13/viper](https://pkg.go.dev/github.com/spf13/viper@v1.21.0?tab=licenses) | `v1.21.0` | MIT |
| [github.com/valyala/fasthttp](https://pkg.go.dev/github.com/valyala/fasthttp@v1.72.0?tab=licenses) | `v1.72.0` | MIT |
| [github.com/wailsapp/wails/v3](https://pkg.go.dev/github.com/wailsapp/wails/v3@v3.0.0-beta.26?tab=licenses) | `v3.0.0-beta.26` | MIT; check nested components separately |
| [go.uber.org/zap](https://pkg.go.dev/go.uber.org/zap@v1.28.0?tab=licenses) | `v1.28.0` | MIT |
| [go.uber.org/zap/exp](https://pkg.go.dev/go.uber.org/zap/exp@v0.3.0?tab=licenses) | `v0.3.0` | MIT |
| [go.yaml.in/yaml/v3](https://pkg.go.dev/go.yaml.in/yaml/v3@v3.0.4?tab=licenses) | `v3.0.4` | MIT for specified ported files; Apache-2.0 for other code; LICENSE and NOTICE apply |
| [golang.org/x/crypto](https://pkg.go.dev/golang.org/x/crypto@v0.57.0?tab=licenses) | `v0.57.0` | BSD-3-Clause |
| [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys@v0.48.0?tab=licenses) | `v0.48.0` | BSD-3-Clause |
| [gopkg.in/natefinch/lumberjack.v2](https://pkg.go.dev/gopkg.in/natefinch/lumberjack.v2@v2.2.1?tab=licenses) | `v2.2.1` | MIT |
| [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite@v1.48.2?tab=licenses) | `v1.48.2` | BSD-style root license; inspect upstream/generated/transitive components separately |

Multiple open-source licenses or file-specific MIT/Apache coverage are not, by themselves, commercial dual licensing. The remaining work is to reconcile the selected artifacts' actual linked/embedded components and notices, and resolve the flagged license/scope questions. No complete legal approval or Foundation eligibility conclusion is implied.

See the [Code signing policy](code-signing-policy.md) for the proposed own-binary boundary and [privacy disclosure](privacy.md) for external services. Sign only the confirmed own artifacts; keep upstream standalone binaries and their original signatures outside that signing allowlist.
