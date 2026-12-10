# Testing the LazyAzure TUI

LazyAzure has two complementary TUI test layers. Use the right one for the job:

| Layer | Location | Speed | Use it for |
|-------|----------|-------|------------|
| **Headless in-process** | `pkg/gui/*_headless_test.go` | milliseconds | All GUI behavior: navigation, scrolling, focus, refresh, search, keybindings, mouse |
| **tmux end-to-end** | `scripts/test-*.sh` | seconds | Real-terminal smoke tests: rendering, colors, the full binary in demo mode |

The rule of thumb: **assert behavior headlessly; use tmux only to prove it works in a real terminal.**

## Headless GUI tests (primary)

These tests run the **real** `Gui` — the same wiring as `Run()` — against gocui's
in-memory simulation screen. No terminal, no tty, no sleeps.

### How it works

- `Gui.Run()` creates a real-terminal gocui and delegates to `gui.runWithGui(g)`.
  Tests call `runWithGui` directly with `gocui.NewGuiOpts{Headless: true, PlayRecording: true}`,
  so the production setup path (views, keybindings, initial loads, main loop) is
  exercised exactly as shipped.
- Key and mouse events are injected through gocui's `PlayRecording` channels
  (`g.ReplayedEvents.Keys` / `.MouseEvents`).
- A `fakeClient` (in the test package, so no import cycle with `pkg/demo`)
  supplies deterministic, deliberately-unsorted data and counts API calls, so
  tests can assert sorting and refresh scoping.
- Async loads are awaited by polling test state, never by `time.Sleep`.

### Harness cheat sheet (`pkg/gui/headless_harness_test.go`)

```go
h := newHeadlessGui(t, newFakeClient(3, 4, 5)) // 3 subs, 4 RGs each, 5 resources each

h.pressKey(tcell.KeyDown)   // injected and *processed* before returning
h.typeText("mid")           // one rune per event
h.click(x, y)               // left click at screen coordinates
h.pressKey(tcell.KeyEnter)  // waits for effects with h.waitFor / h.waitIdle

h.activePanel()             // "subscriptions" | "resourcegroups" | "resources" | "main"
h.selectedSub() / selectedRG() / selectedRes()
h.absIndex("subscriptions") // origin+cursor: absolute list position
h.viewLines("main")         // full buffer (strip ANSI before text assertions)
h.frameColor("main")        // gocui.Attribute, e.g. gocui.ColorGreen
h.viewPosition("main")      // screen coords, for mouse clicks

h.waitFor("RGs loaded", func() bool { return h.gui.rgList.Len() > 0 })
h.waitIdle()                // no panel loading

h.sendQuit()                // quit keys terminate the loop: no sync after
h.expectQuit()              // asserts the loop returned gocui.ErrQuit
```

Why `pressKey` can be trusted: gocui runs the event poller in a separate
goroutine, so an injected event is not necessarily handled when the send
returns. The harness therefore injects a **sentinel key** (F12) through the
same channel and waits for its handler to run on the main loop. Because the
poller is a FIFO, the sentinel running proves every previously injected event
was fully processed. Do not replace this with `gocui.Update` barriers — those
travel on a different channel and can overtake queued input. Quit keys are the
exception: they end the loop, so `sendQuit` skips the sync.

`onView(f)` runs `f` via `gocui.Update` and fails the test if the loop does not
process it within 3s — every view read is implicitly a deadlock check.

### Rules for new headless tests

1. **No fixed sleeps.** Use `waitFor` for async results and the sentinel-backed
   helpers for input. A hung loop must fail via timeout, not pass silently.
2. **No `t.Parallel()`** — gocui keeps a package-global `Screen`.
3. **Assert concrete outcomes** (selected item, cursor index, window contents,
   frame color), not "something changed".
4. **Read `Gui` state under `gui.mu`**; touch views only through `onView`.
5. **Never cause real side effects.** A test must not open a browser or touch
   the clipboard: substitute the launchers with
   `utils.SetBrowserLauncherForTesting` / `utils.SetClipboardWriterForTesting`
   (defer the returned restore). This is why `'o'` and `'c'` can be tested at
   all - without a stub they would open real tabs / overwrite your clipboard.
6. Keep assertions meaningful: when behavior looks odd, decide whether the app
   or the test is wrong — this harness has already caught real bugs
   (unreachable last rows via PgDn, refresh no-op after a cache hit, cursor
   restored outside the viewport, a version-display deadlock).

### Existing coverage

`pkg/gui/gui_headless_test.go` covers: initial render and panel layout, list
navigation and clamping, scrolling including last-item reachability, the
subscriptions → RGs → resources → details flow, Tab/Shift+Tab cycling with
active-panel frame colors, `r` refresh (selection preserved, including when
scrolled, and panel-scoped), list search (filter, backspace, Escape cancel,
Enter confirm), main-panel highlight search with `n`/`N`, quit from every panel
and during search, mouse click-to-select and tab clicks, and `?` version display.

Run just these:

```bash
go test -run TestHeadless -race ./pkg/gui/
```

## tmux end-to-end tests (smoke layer)

These run the compiled binary in a real tmux terminal and assert on captured
pane content. They exist to catch things headless tests cannot: actual
rendering, ANSI colors, Unicode frames, and regressions in the real binary.

```bash
make test-integration        # builds, checks tmux, runs every scripts/test-*.sh
./scripts/test-scrolling.sh  # or run one script directly
```

Scripts (all share `scripts/tui-test-lib.sh`):

| Script | Covers |
|--------|--------|
| `test-scrolling.sh` | List-panel scrolling, page keys, bottom/top clamps |
| `test-search.sh` | `/` search: typing, backspace, cancel, confirm |
| `test-panel-switch.sh` | Tab / Shift+Tab cycling, active panel frame color |
| `test-refresh.sh` | `r` preserves selection; refresh is panel-scoped |
| `test-quit.sh` | Ctrl+C from every panel and during search; `q` from lists |

### Writing a script with the shared library

```bash
#!/bin/bash
source "$(dirname "$0")/tui-test-lib.sh"

start_app 2                       # LAZYAZURE_DEMO=2, isolated HOME/tmp (120x30 by default;
                                  # pass width/height args, e.g. `start_app 2 140 30`)
wait_for "subscriptions" 10       # polls the pane; fails on timeout (= liveness)
assert_panel_active subscriptions
send Down
wait_for_selected subscriptions "Prod-East"
assert_panel_names subscriptions "Prod-East" "Prod-West" "Staging"
check_debug_log                   # fails on panic/fatal/deadlock in this run only
finish                            # prints pass/fail summary, exits non-zero on failure
```

Library guarantees:

- **Isolation:** each run gets its own `mktemp -d` work dir and a private
  `HOME`, so capture files never collide and `~/.lazyazure/debug.log` is
  per-run (no stale-log false passes).
- **Polling, not sleeping:** `wait_for` / `wait_for_selected` poll every 0.1s
  up to a timeout and dump the pane on failure. This doubles as a liveness
  assertion — a hung app cannot pass.
- **Real assertions:** `assert_panel_names` / `assert_selected` take exact
  expected values computed from the deterministic demo data. A failed
  feature is a failure, never a warning.
- **Cleanup:** `trap` kills the tmux session and removes the work dir.

Fixed sleeps are only acceptable for pacing rapid keystrokes (≤0.1s), never as
the way to wait for a result.

### Demo data used by the scripts

- `LAZYAZURE_DEMO=1` — 2 subscriptions, 4 RGs each, 2–4 resources each.
- `LAZYAZURE_DEMO=2` — 15 subscriptions, 20 RGs each, 15 resources each
  (4,500 resources); used for scrolling because lists exceed the panels.

Lists are sorted case-insensitively by name, which is why scripts can hard-code
exact expected windows. If you change `pkg/demo` data names or counts, update
the affected scripts.

## CI

`.github/workflows/test.yml` is the authority on what runs. It gates
formatting and the hermetic unit suite (including the privacy guard), then runs
the tmux integration suite and the race detector. Coverage and deadcode are
reported to the job summary but do not fail the build.

CI only triggers on code, shell, and build-file changes, so a docs-only commit
produces no check at all — verify doc changes by hand instead of waiting for a
green run.

Units are hermetic: tests that would talk to real Azure (credential probing,
network calls) are skipped unless `LAZYAZURE_TEST_LIVE=1` is set. Keep it that
way — new Azure-facing tests should either inject a fake transport (see the
hermetic SDK tests in `pkg/azure/`) or be gated.

Dead code is reported too: `make deadcode` runs `go tool deadcode -test`
(pinned by the `tool` directive in `go.mod`), which lists functions unreachable
from both the binary and the tests, and CI adds the findings to the job summary
(non-blocking). Keep the report empty. Note that plain `go build`/`go vet`
cannot detect unused package-level functions or methods.

Coverage is **reported, not gated**: the workflow writes a per-package table to
the job summary and uploads the profile and HTML report as the `coverage`
artifact. Locally use `make cover` (summary + worst-covered functions) or
`make cover-html`. Treat coverage as a gap finder and a trend, not a quality
score — statement coverage says a line ran, not that its behavior was asserted.

## Screenshots (optional, local only)

Visual checks need a display server and a visible terminal; they are not usable
in CI. Text-based tmux capture is the supported automated path.

```bash
grim /tmp/lazyazure.png                          # Wayland
import -window root /tmp/lazyazure.png           # X11
```

## Troubleshooting

| Symptom | Cause / fix |
|---------|-------------|
| Headless test "Update not processed in time" | The main loop is blocked — a real deadlock or a lock held across a gocui call (see AGENTS.md → Concurrency and gocui) |
| Headless test times out on `waitFor` | The async load never completed, or the injected key hit the wrong view; check `h.activePanel()` |
| Injected keys seem dropped | Ensure you used `h.pressKey`/`h.typeText` (they sync). Never send to `ReplayedEvents` directly except via `h.injectKey` |
| tmux pane empty | `wait_for` timeout — increase the timeout only after checking for a real hang |
| tmux passes locally, fails in CI | CI is headless: use text capture, drop screenshot steps |
| Debug-log check fails | Look at the per-run log in the failure output; fix the panic/deadlock, don't loosen `check_debug_log` |
