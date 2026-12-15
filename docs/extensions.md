# Optional Datastar extensions

Extensions register through Datastar v1.0.4's exported plugin API. Each is
served locally. Load the module on the page that uses it by adding a module
script inside the templ layout or page. For example, to enable URL state:

```templ
<script type="module" nonce={ templ.GetNonce(ctx) } src="/assets/js/extensions/query.js"></script>
```

Use the file for the corresponding extension. The base layout already loads
Datastar core, and each extension imports the same local core module.

## `data-dsx-query` — client-only URL state

Load `assets/js/extensions/query.js` to synchronize client-side presentation state with the URL.

Example markup:

```html
<div data-signals="{view: 'list', pageSize: 20}" data-dsx-query="view,pageSize">
  <button type="button" data-on:click="$view = 'grid'">Grid</button>
  <button type="button" data-on:click="$view = 'list'">List</button>
  <output data-text="$view"></output>
</div>
```

- Only explicitly listed, predeclared **scalar** signals are synchronized.
  Supported types: string, boolean and finite number. Other values are rejected.
- URL parameters override defaults at initialization. On signal change, only
  listed query parameters are updated with `history.replaceState`; pathname,
  hash, unrelated query params and the existing history state are preserved.
  A signal equal to its initial default is omitted from the URL.
- `popstate` restores signal values, including defaults for absent parameters.
  Invalid numbers/booleans fall back to the declared default.
- Datastar's attribute cleanup removes the reactive effect and the event listener
  after DOM removal/morph. Each query parameter should have a single owner.
- Never bind private data, passwords, auth/session tokens or PII to the URL.

**Boundary:** this extension does **not** fetch server fragments, coordinate
requests, or re-render SSR data on Back/Forward. It is appropriate for purely
client-side presentation state (layout, density, expanded section), **not**
for server-owned filters or pagination.
Use `data-dsx-navigate` for server-backed GET filters; `data-dsx-query` is
not a drop-in replacement for Datastar Pro's full `data-query-string`
functionality.

The `dsx-` namespace avoids collisions with official Datastar plugins.
Future extensions should document lifecycle, SSR/history implications, CSP
and browser regression tests before being enabled.

## `data-dsx-debounce` — derived scalar state

Source: `assets/js/extensions/debounce.js`, an independent optional module.
Use it when a draft/computed signal can change through multiple controls,
presets, programmatic code or SSE patches, and other components need a stable
scalar after a quiet period. For a single debounced input action, use Core's
existing event modifier (the next recipe).

```html
<section
  data-signals="{filters: {draft: '', settled: ''}}"
  data-dsx-debounce__delay.300ms="filters.draft -> filters.settled"
>
  <label for="filter-draft">Filter expression</label>
  <input id="filter-draft" data-bind="filters.draft">
  <button type="button" data-on:click="$filters.draft = 'status:open'">Open preset</button>
  <output data-text="$filters.settled"></output>
</section>
```

- The value is **one explicit `source.path -> output.path` pair**, not an
  expression. Use predeclared dotted signal paths up to 128 characters. Each
  segment starts with a letter or underscore and otherwise contains letters,
  digits, underscores or hyphens. Reserved prototype segments and overlapping
  source/output paths are rejected.
- Both signals must start with the **same scalar type**: string, boolean or
  finite number. Values are copied directly; strings are never code or HTML.
  Declare the output as ordinary writable `data-signals` state; computed
  values may be sources, not outputs.
  Empty strings, zero and false are valid. Objects, arrays, null, functions,
  NaN and infinities are unsupported. A later invalid/wrong-type source value
  cancels pending work and preserves the last output; valid values recover.
- The output keeps its declared SSR/current value on initialization. If the
  source differs, its initial value is scheduled after the quiet period.
  Matching defaults need no timer/write. Every valid source change replaces
  the pending value and restarts the delay. Returning to the current output
  cancels an obsolete publication without scheduling a redundant write.
  This debounces changes observed by Datastar's reactive engine, not event
  activity: equal assignments and net-unchanged batches do not restart it.
- Delay defaults to **300 ms**. `__delay.Nms` accepts one integer from 0 to
  60,000 milliseconds. Publication occurs after at least that quiet period;
  browser scheduling/background throttling can delay it. Zero still uses a
  later timer task, so same-task changes coalesce; use Core computed state for
  immediate derivation. There is no leading/throttle mode or event listener.
- Only source value/path presence is reactively tracked. Unrelated signal
  patches or sibling key additions/removals do not reset the timer, and
  reading/comparing the output does not subscribe to it. Deleted sources
  cancel pending work without inventing a missing signal; recreation recovers.
  Computed sources are supported when their dependencies are one-way.
- Each output has one owner across active debounce bindings. A source can
  fan out, and outputs can feed later bindings, but the module rejects known
  direct/indirect cycles. Do not have computed sources or output consumers
  feed their upstream inputs. Synchronous feedback caused by a publication
  is suppressed; the module cannot analyze arbitrary asynchronous application
  feedback. Do not give the output to another writer/storage/URL plugin.
- Owner removal, value changes or delay-modifier changes dispose the old
  effect, cancel its pending timer, release ownership and guard against stale
  callbacks. A reconfigured owner starts fresh; cleanup keeps the last settled
  output. At most one timer exists per owner, and unchanged values do not write.

The module is inert without matching markup and removable by deleting its
separate script tag. No application controller, HTTP client, persistence,
framework, or build step is needed. Consumers own validation, server authority,
request cancellation and autosave logic.

## Debounced values — use Core

Core covers the single-input case below. For a simple client-only preview,
keep the input immediate and copy it to a second signal with event debounce.
Use the source-observing extension above when writers and lifecycle extend
beyond that one event path:

```html
<section data-signals="{draft: '', settledDraft: ''}">
  <label for="preview-draft">Preview text</label>
  <input id="preview-draft" data-bind:draft
    data-on:input__debounce.300ms="el.isConnected && ($settledDraft = $draft)">
  <output data-text="$settledDraft"></output>
</section>
```

- Declare both signals explicitly. Their initial values remain as declared
  until the first input settles; use matching defaults for an initial preview.
- `draft` follows input immediately. `settledDraft` copies its current value
  after at least 300 ms without another input event (browser scheduling may
  delay execution). New input replaces the pending timer. This is trailing
  debounce; throttle instead limits a stream's update rate.
- Assignment preserves strings, numbers and booleans without interpolating
  them into code. Use `type="number"` or `type="checkbox"` with matching
  numeric/boolean signal defaults for those controls; validate application
  input separately. Render text with `data-text`, not HTML injection.
- The handler only writes the output. Programmatic changes to the source
  do not emit input events. Do not have output consumers write the source.
- The `el.isConnected` guard suppresses a pending write after owner removal
  or replacement. Core v1.0.4 removes listeners but **does not cancel pending
  debounce timers on cleanup**. Keep the handler stable: in-place handler
  morphs or removing/re-adding the same node need explicit application timer
  disposal, beyond this recipe's guard.

For a debounced fetch or other action, use Core's event modifier directly;
there is no need for an intermediate signal. Keep server-owned filters in
ordinary GET forms / `data-dsx-navigate` rather than mirroring SSR state.

Do not assume `data-on-signal-patch__debounce` plus a filter is a general
derived-signal solution in this pin: timing precedes filtering, so unrelated
patches can suppress a pending source update.

## `data-dsx-clipboard` — copy explicit public text

Load `assets/js/extensions/clipboard.js` for copy buttons that need consistent feedback and lifecycle
behavior, such as a public share URL and a multiline snippet generated from
public inputs. Each button names the source and its own live status by ID.

```html
<section id="copy-share-url">
  <label for="public-share-url">Public share URL</label>
  <input id="public-share-url" type="url" readonly value="https://example.com/docs/">
  <button id="copy-share-button" type="button" hidden
    data-dsx-clipboard="public-share-url -> copy-share-status">Copy URL</button>
  <p id="copy-share-status" role="status" aria-live="polite"></p>
</section>
<section id="copy-public-example">
  <label for="public-example">Example Go code</label>
  <textarea id="public-example" readonly>fmt.Println("hello")
fmt.Println("world")</textarea>
  <button id="copy-example-button" type="button" hidden
    data-dsx-clipboard="public-example -> copy-example-status">Copy example</button>
  <p id="copy-example-status" role="status" aria-live="polite"></p>
</section>
```

- Render a `button type="button"` with `hidden`, a visible read-only `input`
  (`type="text"` or `type="url"`) or `textarea`, and an empty, dedicated
  `role="status"` element together. IDs are unique in the document and use
  letters, digits, underscores or hyphens. The module reveals a configured
  button. The server-rendered field stays selectable for native manual copy.
  Render public values with normal templ escaping.
- The module copies only the named control's plain-text `.value`. Select a
  public canonical URL or public text explicitly. Keep private data, passwords,
  auth tokens and raw HTML out of copy sources. The module never reads the
  clipboard or listens for paste, and it writes only on trusted pointer or
  keyboard activation with active user activation in a secure context.
- The live region reports `Copying...` while the write is pending, `Copied.`
  when it resolves, and a manual-copy instruction if the browser refuses the
  write or the API is unavailable. `aria-disabled` keeps the button focusable
  while the handler ignores repeated activation during the same write.
- Keep the source and status dedicated to the button and render an empty live
  region when the server changes the source. Removing the button or its
  binding disposes its click listener and button observer. A pending result is
  discarded if a morph replaces its source/status or changes the source value
  or binding. An already-started clipboard write can still finish in the browser.
- The extension attaches its click listener and observer to each configured
  button.

## Copying public text — use the Clipboard API

A one-off public share URL can use a native button, Core's `data-on:click`
and `navigator.clipboard.writeText`. Keep the local recipe when the page
needs its own copy behavior or does not load the optional extension.

Keep the URL visible and selectable in the server-rendered HTML. The button
is hidden until Datastar initializes, so the native manual-copy fallback
also works without JavaScript. Replace the example URL with the server's
escaped, **public canonical URL**, and give each instance unique IDs.

```html
<section id="copy-share-url">
  <label for="public-share-url">Public share URL</label>
  <input id="public-share-url" type="text" readonly value="https://example.com/docs/">
  <button id="copy-share-button" type="button" hidden data-attr:hidden="false"
    data-on:click="
      (async () => {
        if (!evt.isTrusted || el.getAttribute('aria-disabled') === 'true') return;
        const source = document.getElementById('public-share-url');
        const status = document.getElementById('copy-share-status');
        const text = source.value;
        const handler = el.getAttribute('data-on:click');
        const attempt = el._copyURLAttempt = Symbol();
        const current = () => el.isConnected && source.isConnected && status.isConnected
          && el._copyURLAttempt === attempt && source.value === text
          && el.getAttribute('data-on:click') === handler;
        const report = message => { if (current()) status.textContent = message; };
        const failure = 'Copy failed. Select the URL and copy it manually.';
        try {
          if (!window.isSecureContext || !navigator.userActivation?.isActive
            || typeof navigator.clipboard?.writeText !== 'function') throw new Error();
          el.setAttribute('aria-disabled', 'true');
          report('Copying...');
          await navigator.clipboard.writeText(text);
          report('Copied.');
        } catch {
          report(failure);
        } finally {
          if (el._copyURLAttempt === attempt) el.removeAttribute('aria-disabled');
        }
      })()
    ">Copy URL</button>
  <p id="copy-share-status" role="status" aria-live="polite"></p>
  <p>Select the URL and use your browser's Copy command if the button is unavailable.</p>
</section>
```

The native button supports pointer, Enter and Space activation. Copy starts
directly in the trusted click handler, before any `await`; do not debounce,
delay, run on initialization or automatically retry clipboard writes.
HTTPS (or a browser-trusted local development origin), an active user
gesture and browser permission/policy are required by this recipe. An absent
API or a rejected write reports failure; success is announced only after
the write resolves. The live status has no timeout. `aria-disabled` keeps
keyboard focus on the button while the handler blocks repeat attempts;
users can still move focus normally while the write is pending.

Only the explicitly identified input's plain string value is copied.
Never use passwords, credentials, auth tokens, private data, arbitrary HTML,
the entire page or an implicit `location.href` that may contain sensitive
query parameters. Keep values in templ-escaped attributes, not interpolated
into the click expression. This recipe never reads/pastes clipboard data,
requests read permission or uses deprecated `execCommand('copy')`.

Completion callbacks update only the original connected nodes, with the
same source value, handler and latest attempt. Removing/replacing the owner
or reconfiguring its source/handler suppresses stale status. An already
started browser clipboard write cannot be canceled or undone by a DOM morph;
render a fresh empty status when changing the source. No extra module,
global listener, timer, or framework is needed.

## `data-dsx-shortcut` — focus-scoped keyboard expressions

Load `assets/js/extensions/shortcut.js` to share matching, focus and conflict rules
across interactions like a dashboard timeline and a dismissible preview pane.

```html
<div data-signals="{timelineWeek: 1, timelineKeys: false}">
  <label hidden data-attr:hidden="false">
    <input id="timeline-enable-keys" type="checkbox" data-bind="timelineKeys">
    Enable timeline keyboard shortcuts
  </label>
  <section id="timeline" tabindex="0" aria-label="Timeline"
    data-attr:aria-describedby="$timelineKeys ? 'timeline-keys' : null"
    data-dsx-shortcut-scope
    data-dsx-shortcut:arrow-left="if ($timelineKeys && $timelineWeek > 1) { evt.preventDefault(); $timelineWeek-- }"
    data-dsx-shortcut:arrow-right="if ($timelineKeys && $timelineWeek < 52) { evt.preventDefault(); $timelineWeek++ }"
    data-dsx-shortcut:shift-arrow-left="if ($timelineKeys && $timelineWeek > 1) { evt.preventDefault(); $timelineWeek = Math.max(1, $timelineWeek - 4) }"
    data-dsx-shortcut:shift-arrow-right="if ($timelineKeys && $timelineWeek < 52) { evt.preventDefault(); $timelineWeek = Math.min(52, $timelineWeek + 4) }">
    <p id="timeline-keys" hidden data-attr:hidden="!$timelineKeys">
      With focus on the timeline, use Left and Right to move a week. Hold Shift to move four weeks.
    </p>
    <button type="button" data-on:click="$timelineWeek = Math.max(1, $timelineWeek - 1)">Previous week</button>
    <button id="timeline-next" type="button" data-on:click="$timelineWeek = Math.min(52, $timelineWeek + 1)">Next week</button>
    <p>Week <output id="timeline-week" data-text="$timelineWeek">1</output></p>
  </section>
</div>
```

- Put `data-dsx-shortcut-scope` and one `data-dsx-shortcut:<combination>`
  attribute per binding on the same element. Supported combinations are
  `escape`, `arrow-up`, `arrow-down`, `arrow-left`, `arrow-right` and the four
  arrow combinations prefixed with `shift-`. Match `KeyboardEvent.key` and the
  Shift flag exactly. Other combinations, including printable keys, function
  keys, Shift+Escape, Ctrl/Meta/Alt chords and Datastar `__` modifiers, are
  inactive. `html` and `body` cannot own a shortcut.
- The focused element must be the scope or an eligible descendant. A child
  handler can take priority by preventing default or stopping propagation.
  Only the nearest marked scope can act. Mark a nested scope to keep its keys
  local even when it has no matching binding.
- Inputs, editable content, native controls, common ARIA widgets and
  `data-shortcuts-ignore` regions keep their keys. Use `data-shortcuts-ignore`
  for custom keyboard widgets and closed shadow hosts. Exposed shadow-root
  events, text selections, repeats, AltGraph, IME composition (including
  key code 229), fullscreen and open native dialogs/popovers also take
  precedence.
- The attribute value is a trusted Datastar expression with access to `el`,
  `evt`, signals and actions. Call `evt.preventDefault()` only inside the
  branch that acts. The extension does not cancel default behavior or stop
  propagation on its own. Keep normal controls available, label shortcuts,
  and offer a way to disable them. To remap, render a different supported
  attribute and update the visible instructions.
- Each binding has a local listener. Datastar removes it when the binding
  changes or its owner is removed. Adding, removing or changing a binding in
  an SSE morph updates the keys without keeping an old listener.

## Scoped keyboard shortcuts — use native controls and Core

Core v1.0.4 supports `data-on:keydown`, `data-on:keydown__window` and
`data-on:keydown__document`. Use native controls for their standard keyboard
behavior and a local Core expression for a one-off interaction.

This optional example adds **only unmodified Escape**, only when the user
enables it and focus is inside an open Preview disclosure. Its summary
remains the native way to open/close it, including without JavaScript.
Use unique IDs for each instance.

```html
<section id="preview-shortcut">
  <label hidden data-attr:hidden="false">
    <input id="preview-escape-enabled" type="checkbox">
    Enable Escape to close Preview while focus is inside it
  </label>
  <details id="preview-disclosure" data-local-keys
    data-on:keydown="
      const target = evt.composedPath()[0];
      if (!document.getElementById('preview-escape-enabled').checked
        || !el.isConnected || !el.open || !el.contains(document.activeElement) || evt.defaultPrevented
        || evt.key !== 'Escape' || evt.isComposing || evt.keyCode === 229 || evt.repeat
        || evt.ctrlKey || evt.metaKey || evt.altKey || evt.shiftKey || evt.getModifierState('AltGraph')
        || document.fullscreenElement || document.querySelector('dialog[open], :popover-open')) return;
      if (!(target instanceof HTMLElement) || target.getRootNode() !== document
        || target.isContentEditable
        || target.closest('input, textarea, select, [role=textbox], [role=combobox], [role=searchbox], [data-shortcuts-ignore], dialog, [popover]')
        || target.closest('details, [data-local-keys]') !== el) return;
      evt.preventDefault();
      el.open = false;
      el.querySelector(':scope > summary').focus();
    ">
    <summary id="preview-summary">Preview</summary>
    <p>Preview content remains available through the native disclosure.</p>
    <button id="preview-action" type="button">Inspect preview</button>
  </details>
</section>
```

Scope and conflict rules are explicit:

- Match `evt.key === 'Escape'` with **all four modifier flags false**.
  Ignore AltGraph, repeat, IME composition and the legacy composition key code 229.
  No letter shortcut, browser command, `accesskey` or modifier chord is bound.
- A child that already called `preventDefault()` wins. Then editable fields,
  contenteditable, text/combobox/searchbox widgets, native dialogs/popovers,
  and `data-shortcuts-ignore` regions retain their keys. Shadow-root event
  origins are ignored; mark custom/closed-shadow editor hosts with
  `data-shortcuts-ignore` because their internal editability is not exposed.
- Only the nearest disclosure/`data-local-keys` scope may handle the event.
  The parent does not retry a declined nested scope. Focus outside the
  disclosure, a closed disclosure, a disabled opt-in, fullscreen, or an open
  native dialog/popover leave the event alone. Native popup priority also
  applies while focus remains on its invoker. A match closes just that
  disclosure and returns focus to its visible summary.
- Call `evt.preventDefault()` **inside the matching branch**. Do not add
  `__prevent`, `__stop` or `__capture`: Core's `__prevent` runs before the
  expression's guards and would swallow unmatched keys. This recipe does
  not stop propagation or attach global listeners.

No combination is universally free of browser, OS or assistive-technology
conflicts. Keep optional application shortcuts scoped, discoverable and
disableable; do not take over Ctrl/Meta+K, Ctrl/Meta+L, browser navigation or
screen-reader commands. Native controls and application UI must remain usable
without the shortcut. This example is not a replacement for a dialog's or
menu's keyboard implementation.

Core owns the listener and removes it when the attribute/owner is removed
or replaced by a morph. Keep one owner per scope and do not bind the same
action through both `__window` and `__document`. These wider targets still
require focus/editability/conflict guards; choose them only for an actual
application-wide requirement. There are no delayed actions, extra module,
framework, or bundler here.

## `data-dsx-scroll` — observable window/container state

Source: `assets/js/extensions/scroll.js`, an independent optional module.
It supports downstream behaviors such as pausing a log reader's auto-follow
while someone reads earlier entries, or making controls react to sustained
scroll direction. CSS cannot provide application signals or own scheduled
reactive writes; a bare Core scroll expression does not package that lifecycle.
Use CSS for appearance alone (the next recipe), and this bridge for behavior.

```html
<section
  class="log-scroller"
  data-signals="{reader: {y: 0, max: 0, direction: 'idle', past: false}}"
  data-dsx-scroll="y=reader.y; max=reader.max; direction=reader.direction; past=reader.past"
>
  <!-- Application-rendered log entries go here. Give this element overflow:auto and a bounded height. -->
</section>
<p data-text="$reader.max - $reader.y > 64 ? 'Reading earlier entries' : 'Near latest entries'"></p>

<div
  data-signals="{viewportY: 0, scrollDirection: 'idle', headerPast: false}"
  data-dsx-scroll__window__enter.120__exit.72__distance.12="y=viewportY; direction=scrollDirection; past=headerPast"
></div>
```

The value is a semicolon-separated selection of `field=signal.path` bindings.
Choose 1–4 distinct fields; each output is a predeclared scalar with one owner.
Safe dotted paths are accepted; duplicate/overlapping paths and prototype
segments are rejected, including across different owners. Never share these
outputs with URL/storage plugins or other writers.

| Field | Declared type | Published value |
| --- | --- | --- |
| `y` | finite number | Native vertical offset clamped to `0..max`, in CSS pixels |
| `max` | finite number | `max(0, scrollHeight - clientHeight)` for the selected source |
| `direction` | string: `idle`, `up` or `down` | Direction of sampled movement, with a reversal deadband |
| `past` | boolean | Hysteretic threshold state; enter high, leave low |

- The element itself is the default scroll source. `__window` observes the
  document scroller; its DOM owner can be a separate marker. Nested container
  events are ignored by outer/window observers. Each source can have several
  owners only when their output paths are disjoint; one scroll attribute per
  owner. This first module is vertical only.
- Default thresholds are `__enter.96__exit.64` pixels. Set `past=true` at
  `y >= enter`, false at `y <= exit`, and retain its previous state between
  the two. Both accept integer pixels `0..1000000` (enter must be at least 1)
  and require `exit < enter`; set both when customizing a lower enter value.
- `__distance.8` defaults to an 8-pixel direction deadband (integer 1–1000).
  Starting from `idle`, accumulate distance from the initial sample. Once
  moving down/up, track the highest/lowest sampled position and reverse only
  after that much opposite movement. Tiny changes do not flip direction.
  Direction persists while stationary; returning to `y=0` resets it to `idle`.
  Programmatic scroll changes are measured too; this is not proof of user intent.
- Declare usable SSR defaults, normally `0`, `0`, `'idle'`, `false`. The module
  subscribes and synchronously samples the actual current/restored position;
  initial direction is `idle`, and initial `past` is recalculated outside the
  deadband or retains the declared boolean inside it. A non-scrollable source
  publishes zero position/range and idle direction. Keep essential UI visible
  before initialization and avoid hiding focused controls in consumers.
- Passive scroll listeners coalesce into at most one pending animation frame
  per owner. Each frame samples the latest native position and publishes only
  changed fields in one batch. The module does not subscribe to its outputs,
  run an inactivity timer or infer movements between sampled frames.
- Window resize and container `ResizeObserver` notifications resample the
  source. After content-only growth/shrink, dispatch
  `owner.dispatchEvent(new Event('dsx-scroll-refresh'))` to resample without
  scrolling. For `__window`, dispatch it on the marker owner. Applications
  own the timing of content updates and any auto-follow/request action.
- Removal or attribute/modifier reconfiguration disposes listeners/observers,
  cancels the pending frame, releases output ownership, and guards stale
  callbacks. Cleanup retains the last output snapshot; a new owner samples
  its own source. There is no automatic URL/history/storage persistence,
  HTTP action, or programmatic scrolling.

The module is inert without its attribute and removable by deleting its
separate script tag. Chromium regressions cover actual window/container
movement, direction and threshold boundaries, nested sources, refresh,
frame coalescing, reconfiguration, stale callbacks, cleanup and nonce CSP.

## Scroll-driven appearance — prefer CSS

For purely visual requirements, keep a header visible with CSS sticky
positioning and use an optional CSS scroll timeline for decoration. These
complement the behavioral scroll-state module above; they do not replace
observable direction, hysteresis or lifecycle-managed signals.

This reader has a persistent heading and a decorative progress line. The
scroll owner is **the reader container**, not the window or an outer
scroller. It works without JavaScript. Use unique IDs for each instance:

```html
<section id="reader-panel" class="reader-panel" tabindex="0" role="region" aria-labelledby="reader-title">
  <header class="reader-header">
    <h2 id="reader-title">Preview</h2>
    <div class="reader-progress" aria-hidden="true"></div>
  </header>
  <article class="reader-content">
    <p>A server-rendered preview remains readable before any JavaScript runs.</p>
    <p>The heading stays visible while this container scrolls.</p>
    <p>Use the scrollbar, wheel, touch or keyboard to move through the content.</p>
    <p>The progress line is decorative; it does not hide navigation or content.</p>
    <p>Scrolling another container does not change this reader's progress.</p>
    <p>Scrolling upward reverses the visual progress directly.</p>
    <p>Returning to the top restores the start of the timeline.</p>
    <p>No client signal, history entry or stored preference is required.</p>
  </article>
</section>
```

Put these rules in a **same-origin external stylesheet**, such as the
application's existing `assets/css/app.css`; inline styles conflict with
this starter's CSP. The snippet is documentation, not a default UI change.

```css
.reader-panel {
  max-block-size: 16rem;
  overflow: auto;
  border: 1px solid var(--border);
  scroll-timeline: --reader-scroll block;
}
.reader-header {
  position: sticky;
  inset-block-start: 0;
  z-index: 1;
  padding: 0.5rem;
  background: var(--background);
  color: var(--foreground);
}
.reader-content { padding: 0.5rem; }
.reader-progress {
  block-size: 0.25rem;
  background: var(--primary);
  transform-origin: left;
  transform: scaleX(0);
  visibility: hidden;
}
@supports (scroll-timeline: --reader-scroll block) and (animation-timeline: --reader-scroll) {
  @media (prefers-reduced-motion: no-preference) {
    .reader-progress {
      visibility: visible;
      animation: reader-fill 1ms linear both;
      animation-timeline: --reader-scroll;
    }
    @keyframes reader-fill {
      from { transform: scaleX(0); }
      to { transform: scaleX(1); }
    }
  }
}
```

The named timeline resolves to the reader ancestor, including when readers
are nested. For a genuine **document-wide** visual timeline, explicitly use
`animation-timeline: scroll(root block)` instead. Sticky uses the nearest
ancestor with a scrolling mechanism: accidental `overflow` on an ancestor
can change its owner. Set an inset and allow enough scrolling content.

Without scroll-timeline support, or with reduced motion, the progress line
is hidden and the heading stays sticky. Its space is reserved, and the
heading/content never depend on animation. CSS samples the browser's actual
position, including restored positions; there is no SSR signal default or
hydration write to flash a header into the wrong state. Declare
`animation-timeline` after the `animation` shorthand, which resets it.

This is **position-based appearance**, not a direction/velocity signal or a
hysteretic hide-on-scroll controller. CSS progress simply reverses on upward
scroll; it cannot replace a behavioral contract that accumulates movement
or uses distinct enter/exit thresholds. Do not hide focused controls or make
essential navigation depend on animation.

For actions at a visible sentinel, use Core's `data-on-intersect`. The
existing `data-dsx-intersect` supplies viewport visibility booleans when
that is the actual requirement; it does not expose custom scrolling roots,
offset or direction. Core can bind `data-on:scroll__passive` to a container
or `data-on:scroll__window__passive` to the window. A listener alone does not
provide frame coalescing, initial sampling, hysteresis or pending-work
cleanup. Do not infer those guarantees from a timing modifier or paste an
unmanaged `requestAnimationFrame` callback into `data-effect`.

CSS requires no application listeners, scheduled writes or signal ownership
to clean up after a morph. Nothing automatically synchronizes scrolling to
the URL, history or storage.

## `data-dsx-persist` — explicit local/session storage

Source: `assets/js/extensions/persist.js`. This extension registers with the
existing local Datastar v1.0.4 bundle. It is inert unless an element uses
`data-dsx-persist`. It needs no Node runtime, external JavaScript framework,
or build step.

Example markup:

```html
<div
  data-signals="{panel: 'summary', rows: 20}"
  data-dsx-persist="local:preferences-v1:panel,rows"
>
  <button type="button" data-on:click="$panel = 'details'">Details</button>
</div>

<div
  data-signals="{activeTab: 'overview'}"
  data-dsx-persist="session:tabs-v1:activeTab"
>
  <button type="button" data-on:click="$activeTab = 'settings'">Settings</button>
</div>
```

The attribute value uses `local|session:namespace:signal[,signal]`.

- `local` uses `localStorage` across browser restarts; `session` uses
  `sessionStorage` for the current tab's session, including page reloads.
- The namespace is an **explicit, versionable, application-defined** name
  (letters, numbers, underscores or hyphens). Storage keys are namespaced as
  `dsx:persist:v1:<namespace>:<signalPath>`. Change the namespace when
  stored values need a schema reset or different defaults.
- Only the listed, **already declared** Datastar Signals are read/written;
  1–16 distinct safe paths per attribute. Storage entries are separate per
  signal. Paths may be dot-separated, e.g. `ui.sidebarOpen`.
- Supported values: strings, booleans and finite numbers. On hydration,
  stored JSON is decoded only when its type matches the signal's declared
  default. Missing, malformed, wrong-type, or oversized entries (over
  16,384 UTF-16 code units per stored JSON entry) are ignored; the
  declared default remains in effect.
- Hydration takes place **before the reactive writer subscribes**, so a
  page refresh does not overwrite saved preferences with defaults. Returning
  a signal to its declared default removes its key, rather than writing a
  redundant default snapshot.
- Browser storage may be unavailable (private-mode restrictions, security
  policy, quota limits). Storage errors are ignored without interrupting
  Datastar or preventing ordinary interaction.
- When the owning DOM element is removed/morphed, Datastar disposes the
  writer effect. The plugin preserves the original default for each key
  during reattachment within the same document, so remounting an owner
  cannot mistake a previously restored value for a new default. Do not
  declare multiple owners for the same storage key.
  Cross-tab synchronization and schema migrations are intentionally not
  implemented by this first module.

**Security / source of truth:** Web Storage is readable by same-origin
JavaScript and persists outside the request. Never store secrets, access
tokens, health/financial/personal data, passwords or authentication/session
credentials. Only opt in **non-sensitive client-only UI state** (panel choice,
density, safe drafts with no private content). Avoid persisting server-owned filters
and signals controlled
by `data-dsx-query`: restoring a local value can conflict with the URL and
server state. Persisting a text field requires an explicit privacy review
even when it is a UI draft. Stored content is untrusted; never rely on it
for security or authorization decisions.

## `data-dsx-navigate` — server-backed GET navigation

Load `assets/js/extensions/navigate.js` to enhance regular GET forms with
Datastar. The form still submits a normal GET when JavaScript is unavailable.

The smallest working integration uses a regular GET form:

```html
<form method="get" action="/search" data-dsx-navigate="navigationURL">
  <input name="q" type="search" />
  <button type="submit">Filter</button>
  <p data-dsx-navigation-status role="status" aria-live="polite"></p>
</form>
```

The Go handler responds to a request marked `Datastar-Request: true` with a
**finite** Datastar SSE stream containing (1) at least one element patch and
(2) a signals patch with a top-level string `navigationURL` containing the
**normalized canonical path**. For example:

```json
{"navigationURL": "/search?q=apple"}
```

The attribute value names that top-level signal field. Datastar Core handles
the SSE stream and DOM morphs. The extension delegates the fetch to the
existing Datastar `get` action using form encoding and a per-request
`AbortController`, so requests to different URLs cancel one another within
this form. Only the latest successful request can push a URL, and the URL is
committed **after** both the HTML patch and canonical path arrive. An
incomplete or interrupted stream **after any DOM patch** triggers a reload
of the last committed URL, including when the Datastar request rejects.
That "uncommitted DOM" state is retained across canceled requests: if the
replacement fails before receiving any patches of its own, the client still
reloads the last committed SSR URL instead of leaving the predecessor's
partially rendered results on screen.

Finite navigation disables **Datastar-level** transport retries with
`retryMaxCount: 0` (the pinned Datastar Core transport otherwise retries
network exceptions even with `retry: "never"`). Browsers may transparently
retransmit an idempotent GET if the TCP connection closes **before any HTTP
response headers**. That network-layer behavior is outside Datastar and
JavaScript retry controls; it must not be confused with Datastar-level
retries. The browser regression therefore starts an SSE response before
truncating it and checks for zero Datastar `retrying` events.

URLs are restricted to a **same-origin absolute path on the form's route**.
The client does not accept an arbitrary host, fragment, or the internal
`datastar` signal parameter as a canonical URL. Query strings are
server-authored, not guessed from form input.

`popstate` deliberately performs a **full document reload** so the URL,
input values, list, count, errors, and canonical link always agree. This
does not preserve client-only DOM state or implement a SPA router; normal
links and page refresh work unchanged.

### Dependent state

When server-owned filters change without a page reload, existing forms and
hidden redirect fields can otherwise keep a stale URL. Explicitly mark
elements that should follow the committed path:

- `data-dsx-navigation-sync="action"` on a form updates its action.
- `data-dsx-navigation-sync="value"` on a hidden input updates its value.
- `data-dsx-navigation-sync="hide-without-query"` on a link hides it when
  the committed path has no query parameters.
- `data-dsx-navigation-sync="clear-text"` clears transient status text after
  navigation, without affecting any submitted form fields.

The current page also keeps its `<link rel="canonical">` in sync while
preserving the configured public origin.

**Scope and limits:** Use one enhanced GET-form owner for a shared result
region. This is not a generic client-side router, and it does not enhance
POST/create flows, infinite scrolling, or cross-route navigation. Named
submitters and buttons overriding form submission retain native behavior.
When a native submitter is used during an in-flight enhanced GET, the plugin
first aborts and awaits the Datastar transport's submit-listener cleanup,
then reissues the native form submission with its original submitter.
This avoids the pinned Datastar transport swallowing the fallback submit.
A failed request leaves the last committed URL and results unchanged and
shows a short accessible status. Do not include confidential data in URL
filters. Browser tests cover normal submission, Back/Forward, stale
responses from different URLs, failure handling and CSP compatibility.


## `data-dsx-media` — reactive CSS media query signals

Source: `assets/js/extensions/media.js`. The module independently registers a
Datastar Core v1.0.4 attribute and has no dependencies other than the already
self-hosted Datastar bundle. With no `data-dsx-media` attribute it is inert;
the optional module script can be removed entirely.

Use semicolon-separated `booleanSignal=media query` bindings:

```html
<div
  data-signals="{ui: {prefersDark: false, reduceMotion: false, compact: false}}"
  data-dsx-media="ui.prefersDark=(prefers-color-scheme: dark); ui.reduceMotion=(prefers-reduced-motion: reduce); ui.compact=(max-width: 768px)"
>
  <output data-text="$ui.compact ? 'Compact' : 'Wide'"></output>
</div>
```

- Each target must be a **predeclared boolean Datastar signal**. The plugin
  initializes it from `window.matchMedia(query).matches`, then subscribes to
  `MediaQueryList` `change` events. No polling, fetch, client router,
  storage, Node runtime, or bundler.
- Media queries can be standard viewport breakpoints, color-scheme and
  reduced-motion preferences, contrast, print media, and compound queries.
  Separate bindings with **semicolons**, not commas (commas can be part of
  CSS media query syntax). The first `=` separates the path and query.
- A single attribute accepts 1–16 unique, **non-overlapping** signal paths.
  Safe dotted paths are supported (e.g. `ui.compact`). Reserved JavaScript
  prototype segments are blocked. Each signal path is limited to 128
  characters, each media query to 512 characters.
- The listeners are attached **before** the initial snapshot is committed
  with a single Datastar `mergePaths` update. Modern
  `addEventListener('change')` is used when available, with a legacy
  `addListener` fallback for older WebViews. No `matchMedia` support means
  server-rendered defaults remain unchanged.
- When the owning element is removed/morphed, Datastar runs the returned
  cleanup, removing all listeners. As with the other extensions, give each
  signal a single owner; do **not** combine the same media-owned signal with
  `data-dsx-query` or `data-dsx-persist`.

**Important:** `prefers-color-scheme` reflects the **operating-system/browser
preference**. The plugin publishes that preference to a signal. Prefer native CSS media queries for purely visual layout and
animation rules; use `data-dsx-media` when application *behavior* or content
needs a boolean preference/viewport signal. Signals become accurate when
JavaScript initializes, so keep SSR defaults usable without JavaScript.

The real Chromium regression exercises initial matches, live breakpoint and
preference changes, listener cleanup after owner removal, and strict CSP
nonce compatibility.



## `data-dsx-intersect` — reactive viewport visibility

Source: `assets/js/extensions/intersect.js`. Datastar Core v1.0.4 **already
provides** `data-on-intersect`, with `__once` and percentage thresholds,
for running actions such as lazy loading or an SSE pagination request.
This optional extension does **not** duplicate the action runner or introduce
another fetch implementation. It adds the missing complementary capability:
a predeclared **boolean Datastar signal that follows an element's visibility**.

```html
<div data-signals="{heroVisible: false, chartEverSeen: false}">
  <figure data-dsx-intersect="heroVisible">
    <output data-text="$heroVisible ? 'Visible' : 'Offscreen'"></output>
  </figure>
  <figure data-dsx-intersect__once="chartEverSeen">
    <img alt="Statistics" data-attr:src="$chartEverSeen ? '/assets/stats.png' : null">
  </figure>
</div>
```

Use one safe, already-declared boolean signal path as the attribute value.
Dot-separated names such as `ui.inViewport` are supported, excluding
prototype-related names. One owner per signal; do **not** also control it
through `data-dsx-query` or `data-dsx-persist`.

The plugin uses one native `IntersectionObserver` per opt-in element and
reacts to true **and** false transitions. No polling, network requests,
global app controller, bundler, or Node runtime is necessary.

Optional attribute modifiers:

- **`__once`**: a one-shot *latch*: set the signal to true on first entry,
  then disconnect; do not clear true on exit, cleanup or reattachment.
  Useful for deferring a resource until it is first near/inside the viewport
- **`__half` / `__full`**: require at least 50% / 100% visibility
- **`__threshold.25`**: custom visibility threshold, 0–100 percent
  (exclusive with `__half` and `__full`)
- **`__margin.200`**: extend the root rectangle by 200 pixels on every
  side before reporting intersection; nonnegative integer 0–2000 pixels.
  Useful for prefetching content *before* it comes into view

For example, a preload hint using both modifiers:

```html
<section data-signals="{preload: false}">
  <div data-dsx-intersect__once__margin.200="preload">
    <img alt="Preview" data-attr:src="$preload ? '/assets/preview.avif' : null">
  </div>
</section>
```

With no `__once`, leaving the observed area resets the signal to false.
Cleanup from Datastar morph/removal disconnects the observer and resets a
live true signal to false. An already-latched `__once` signal remains true.
Stale callbacks after cleanup are ignored. If `IntersectionObserver` is
unavailable, the declared SSR default remains unchanged.

For **infinite scrolling or server-driven lazy loading**, use the **built-in**
`data-on-intersect__once` to trigger Datastar's own `@get` action on the
visible sentinel, then have the server emit the next sentinel with the next
page. Datastar owns SSE parsing and request cancellation; this extension
does not issue requests or automatically retry them. Coordinate pagination
cursors, request idempotence, loading and error states in the application
rather than inventing a second client-side request framework.

The Chromium regression exercises offscreen state, `__margin` preloading,
entry, exit, `__once` latching, cleanup, and strict nonce CSP compatibility.

## `data-dsx-network` — browser connectivity hint

Load `assets/js/extensions/network.js`, declare a writable boolean, and bind it on an element.

```html
<section data-signals__ifmissing="{ui: {browserOnline: true}}">
  <p data-dsx-network="ui.browserOnline" role="status"
     data-text="$ui.browserOnline ? '' : 'Your browser appears to be offline.'"></p>
</section>
```

- Use one attribute per document. Any number of components can read the
  signal. The value is a predeclared dotted signal path up to 128 characters.
  Segments start with an ASCII letter and may contain letters, digits,
  underscores, or hyphens. Reserved prototype segments and `datastar` are
  excluded. Invalid bindings and additional owners are ignored.
- The owner subscribes to window `online` and `offline` events and reads
  `navigator.onLine` at startup and on each event. It writes only when the
  boolean signal differs from that value. Reserve the signal for this binding
  and keep it out of server patches and other extensions' outputs.
- The example starts with an empty status. That SSR default also works without
  JavaScript or a boolean `navigator.onLine` value. When Datastar removes or
  reconfigures the attribute, the listeners are released and the signal
  retains its last value until a new owner takes a fresh reading.

The browser can report online when the server, internet, or a particular
endpoint is unreachable. Use the hint for status messaging and let actual
request results drive error handling and correctness decisions. Authorization
and security decisions belong on the server. The module uses only browser
events and Datastar signals, with no requests, polling, storage, or URL and
history updates. Chromium tests cover the recipe under nonce CSP, including
initial sampling, event delivery, missing API support, and owner cleanup.

## `data-dsx-resize` — element size signals

Use CSS container queries for visual changes such as stacking a legend. A
time-series chart in a draggable split pane also needs to decide how many
samples to render when the pane resizes. The chart can use one sample per
eight pixels of plot width even when the viewport stays the same size.
This recipe exposes the sample budget to the chart's renderer and supplies
a usable 20-sample default in the server-rendered HTML.

```html
<section data-signals__ifmissing="{chart: {width: 160, height: 0, compact: false}}">
  <div id="chart-pane" data-dsx-resize__enter.320__exit.360="width=chart.width;height=chart.height;compact=chart.compact">
    <div id="chart-plot"></div>
  </div>
  <p data-computed:sample-budget="Math.max(1, Math.floor($chart.width / 8))">
    Sample budget <output id="chart-budget" data-text="$sampleBudget">20</output>
  </p>
</section>
```

- Opt in on the HTML element whose size matters. The value accepts any
  nonempty subset of `width=path`, `height=path`, and `compact=path`, joined
  with semicolons. Use one resize attribute per element and one writer per
  output. Declare writable finite numbers for `width` and `height` and a
  writable boolean for `compact` before the attribute initializes. Dotted
  paths are up to 128 characters, with segments starting with an ASCII
  letter and continuing with letters, digits, underscores, or hyphens.
  Prototype-related segments and `datastar` are reserved.
- Width and height are physical content-box dimensions in CSS pixels,
  excluding padding and borders and measured before transforms. Values
  round to the nearest integer, with halves rounding up. The first
  notification from the browser supplies the initial measurement. The
  declared defaults stay in place until then and in browsers without
  `ResizeObserver`.
- Compact state uses the rounded width. The first measurement is compact
  at or below the enter width. Later measurements enter at or below that
  width, exit at or above the exit width, and retain the previous state
  in between. Defaults are 320 and 360 CSS pixels respectively. Set
  `__enter.N` and `__exit.N` on a binding that includes compact, using
  integers from 0 through 999999 with enter strictly below exit.
- Notifications coalesce to the latest measurement for the next animation
  frame and changed outputs publish together. Effects run outside native
  resize delivery, and idle elements schedule no frames. Give the measured
  pane a size set by its surrounding layout and let the signals control
  rendering inside it. For compact controls whose layout affects the pane
  width, choose a hysteresis band wider than that change to keep the two
  layouts from repeatedly switching.
- Datastar reconfiguration or removal disconnects the observer, cancels
  pending work, and releases the paths. The signals retain the last
  measurement until a new owner takes a reading. Late callbacks are ignored.

Chromium exercises the chart recipe, resize-induced layout changes, and
observer cleanup.
