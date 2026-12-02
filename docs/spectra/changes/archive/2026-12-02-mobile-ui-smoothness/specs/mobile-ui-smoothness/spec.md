## Purpose

Mobile UI smoothness defines an observable headless verification baseline, continuous top-layer sheet exit and viewport-stabilized sizing, lifecycle-isolated in-memory session preview caching, and safe-area/scroll regression guards for mobile and Telegram WebView clients without changing backend APIs or adding external dependencies.

## ADDED Requirements

### Requirement: Top-layer sheet exit transition and viewport-stabilized height locking
The mobile `ComposerTools` `<dialog>` sheet SHALL play an observable exit transition when dismissed while respecting `prefers-reduced-motion` and browser capabilities. Supporting browsers SHALL use `overlay` and `transition-behavior: allow-discrete` verified via display-transition capability probing, while environments lacking native top-layer exit transitions SHALL apply a `data-closing` state, keep the dialog visibly animating (`opacity` or `transform`) until `getAnimations()` finishes or a bounded safety timeout elapses, remove `data-closing` prior to invoking `.close()`, and return focus to the Plus trigger. Under `prefers-reduced-motion: reduce`, dismissal SHALL complete without blocking when no running CSS animation exists. When Plus is activated while a chat input holds keyboard focus, the client SHALL blur the input first, wait for `window.visualViewport` stabilization above the keyboard threshold (bounded by a safety timeout), lock `--tools-height` once, and freeze sheet height across the opening transition (`<= 1px` height delta) while preserving the draft text and existing `mobile-composer-sheet` accessibility, history-marker, and `Telegram BackButton` contracts.

#### Scenario: Closing native or fallback sheet animates visibly and clears closing state
- **WHEN** the user closes an open mobile `ComposerTools` sheet in a native `overlay` browser or in an environment falling back to `data-closing`
- **THEN** in the fallback environment the dialog remains visible with changing `opacity` or `transform` during the exit window before `.close()` completes, `data-closing` is removed after closing, and focus returns to the Plus trigger (an attribute-only `.close()` with zero visible transition fails verification)

#### Scenario: Activating Plus while keyboard is open stabilizes viewport before locking height
- **WHEN** the user taps Plus (`聊天工具`) while the mobile textarea is focused and `window.visualViewport` is keyboard-constrained
- **THEN** the textarea blurs first, sheet height locks only after `visualViewport.height` stabilizes above the keyboard threshold, sheet height stays continuous (`<= 1px` change) throughout opening and viewport restoration, and existing draft text remains intact

##### Example: Plus tapped during active keyboard resize
- **GIVEN** a `390x844` touch viewport with textarea focused and `visualViewport.height = 510`
- **WHEN** the user taps Plus and `visualViewport.height` restores to `844`
- **THEN** textarea blurs first, `--tools-height` locks after viewport stabilization instead of jumping from `357px` to `590.8px` mid-open, and the draft text remains preserved

#### Scenario: Reduced motion shortens exit without blocking dismissal
- **WHEN** `prefers-reduced-motion: reduce` is active and no running CSS animation is returned by `getAnimations()`
- **THEN** `dialog.close()` completes immediately without deadlocking or leaving `data-closing` attached

### Requirement: Lifecycle-isolated bounded in-memory session timeline preview on revisit
The chat socket hook SHALL maintain an in-memory bounded LRU preview cache (capped at `8` sessions and never persisted to `localStorage`, `sessionStorage`, or `IndexedDB`) keyed by authentication generation, `sessionId`, and scope (`tgScopeKey` when Telegram is active) so revisiting a recently opened owner session renders cached messages immediately instead of blocking behind a loading placeholder while WebSocket `sync` is in flight. Guest and share-snapshot sessions (`isGuest` or `guestSnapshot`) SHALL NOT read from or populate the owner preview cache. The client SHALL purge cached entries immediately on `reset`, explicit logout, `401` authentication expiry, owner/guest identity change, or `telegram_scope` mismatch, and authoritative `sync` or HTTP pagination responses SHALL replace stale cached entries whenever ranges do not overlap, `sync` returns empty, `tgScopeChanged` occurs, or authoritative tail messages supersede or delete previously cached tail messages. An optional `prefers-reduced-motion: no-preference` CSS `transform` entry transition (estimated `180ms`) SHALL remain disabled under `prefers-reduced-motion: reduce`.

#### Scenario: Revisit recently opened session before sync completes
- **WHEN** an authenticated owner switches from session A to session B and back to session A while the new WebSocket `sync` payload is delayed
- **THEN** session A renders its cached preview message list before `sync` completes without showing the blank loading placeholder and reconciles authoritative updates once `sync` arrives

#### Scenario: Auth expiry, logout, reset, or scope change purges cached timeline
- **WHEN** a session triggers `reset`, the owner logs out, a `401` response expires the session before re-login, or a Telegram session receives a different verified `telegram_scope`
- **THEN** prior cached entries are invalidated across authentication generations and reopening the same session ID with delayed `sync` shows zero stale messages from the prior session or scope

#### Scenario: Guest and share snapshot sessions do not read or populate owner preview cache
- **WHEN** a session runs in `isGuest` or `guestSnapshot` mode after an owner session has been cached
- **THEN** the guest or snapshot view neither hits nor writes the owner preview cache and exposes zero private owner history

#### Scenario: Authoritative sync replaces stale or deleted cached messages
- **WHEN** a cached preview contains tail messages that are absent from or non-overlapping with the subsequent authoritative `sync` payload
- **THEN** authoritative server messages replace the stale cached tail entries so deleted or superseded messages do not persist in the timeline

##### Example: Bounded LRU eviction and lifecycle isolation
| Event | Cache State | Observable Result |
| ----- | ----------- | ----------------- |
| Open 9 distinct owner sessions sequentially | Retains 8 most recent; evicts oldest | Reopening 9th-oldest shows loading state; reopening recent 8 renders preview immediately |
| Session `reset` followed by reopening `s-1` with delayed `sync` | Purges `s-1` cache entry on `reset` | Reopened `s-1` shows zero pre-reset messages before `sync` |
| `401` auth expiry or logout followed by re-login to `s-1` | Bumps auth generation and clears cache | Reopened `s-1` after re-login shows zero pre-expiry messages before `sync` |
| Owner session cached then guest/snapshot opened | Guest bypasses owner cache namespace | Zero owner messages leak to guest/snapshot view |
| Telegram scope changes (`acc1:peer1` -> `acc2:peer2`) | Drops entries mismatched to `acc2:peer2` | Zero `acc1:peer1` messages render after `sync` |

### Requirement: Visual-viewport safe-area stability and fallback regression guard
On coarse-pointer mobile viewports, `window.visualViewport` layout synchronization SHALL keep the visible top header position (`headerRect.top - visualViewport.offsetTop`) within `2px` of its safe-area origin across both `offsetTop = 0` and non-zero `offsetTop` states (such as `334px`), SHALL leave zero uncovered gap beneath the composer, and SHALL fall back cleanly to `100svh` without unhandled errors when `window.visualViewport` is undefined. Existing intentional `focusin` scroll-protection timing SHALL remain intact until real-device OS keyboard evidence demonstrates a defect, and real-device iOS or Android `interactive-widget` layout shrinkage that cannot be observed in headless mocks SHALL be reported as `unmeasurable` or `NOT_RUN`.

#### Scenario: Visible geometry stays anchored within safe-area when accounting for visualViewport offsetTop
- **WHEN** a coarse-pointer mobile input receives focus under simulated `window.visualViewport` resize and non-zero `offsetTop` (`0` and `334`)
- **THEN** visible header coordinates computed after subtracting `visualViewport.offsetTop` stay within `2px` of safe-area origin and composer bottom leaves zero uncovered gap

#### Scenario: Missing visualViewport degrades safely
- **WHEN** `window.visualViewport` is undefined on focus or blur of a mobile input
- **THEN** no unhandled page error is thrown and the app container retains `100svh` sizing

### Requirement: Streaming manual-scroll disengagement and evidence-gated follow alignment
During active `delta` streaming, manual upward scrolling SHALL immediately disengage auto-follow so subsequent `delta` updates do not pull the user back toward the bottom. When auto-follow remains engaged, rendered updates SHALL keep `bottomGapPx <= 2px` and monotonically advance `scrollTop` so a non-following regression fails verification. Changes to `delta` batching cadence (`requestAnimationFrame` vs timer batching) SHALL remain deferred unless an in-page `>= 60Hz` burst probe on `>= 20k` character messages measures `parseMarkdown` invocation count and cumulative duration proving benefit, and optional removal of redundant `smooth` `scrollIntoView` calls during pinned auto-follow SHALL preserve smooth scrolling on explicit jump-to-latest activation.

#### Scenario: User scrolls up mid-stream
- **WHEN** the user manually scrolls upward during active `delta` streaming
- **THEN** auto-follow disengages immediately and subsequent `delta` updates do not pull `scrollTop` back to the bottom

#### Scenario: Pinned auto-follow maintains bounded bottom gap
- **WHEN** consecutive `delta` events arrive while the user remains pinned at the bottom of a chat session
- **THEN** visible scroll position follows each rendered update with `bottomGapPx <= 2px` (a non-following implementation fails verification), while unmeasured `parseMarkdown` cost or real-device render cadence is classified as `hypothesis` or `unmeasurable`
