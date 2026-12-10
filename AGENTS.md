# LazyAzure — Agent Guidelines

TUI for browsing Azure resources (lazydocker-style). Go + [gocui](https://github.com/jesseduffield/gocui) + Azure SDK for Go, auth via `DefaultAzureCredential`.

This file holds only what you cannot cheaply derive from the code: hard rules, traps that have already caused bugs, and repo policy. It deliberately names rules rather than current symbols — if a rule here is stale, treat that as a bug in the rule, not an invitation to enumerate.

Where the rest lives:

- `README.md` — user-facing docs: install, controls, auth, demo mode, debug logging, cache sizing, terminal support
- `docs/TUI_TESTING.md` — GUI testing reference (headless harness + tmux scripts)
- `THIRD-PARTY-NOTICES.txt` — dependency licenses
- `Makefile`, `pkg/gui/gui.go`, `pkg/gui/cache.go` — commands, timing/layout constants, cache implementation

## Commands

```bash
make build              # build (version info baked in)
make test               # hermetic unit tests — must stay offline
make check              # fmt + lint + test
make test-race          # race detector
make test-integration   # tmux end-to-end suite (builds first)
make cover              # coverage summary + worst-covered functions
make deadcode           # functions unreachable from binary AND tests
LAZYAZURE_DEMO=1 ./lazyazure   # mock data, no credentials needed
```

## Concurrency and gocui

The highest-risk area in this codebase; most historical bugs are lock mistakes.

- **Never hold `gui.mu` while calling gocui** (`Update`, `UpdateAsync`, `SetCurrentView`, view writes) or while doing I/O.
- **Never call a `Gui` method that takes the lock while already holding it.** Snapshot with `RLock`, unlock, do the work, `Lock` only to mutate.
- UI updates triggered from keybindings/callbacks must go through the async update path, never a synchronous draw from the handler.
- Long operations run in their own goroutine and are cancelled via context when the user navigates away.

```go
gui.mu.RLock()
count := len(gui.items)
gui.mu.RUnlock()
gui.selectItem() // safe: acquires the lock itself
```

## Testing

**Every change needs a test.** Match the layer:

| Change | Test |
| --- | --- |
| Domain model / JSON | `pkg/domain/` |
| Azure client or SDK handling | `pkg/azure/`, fake transport rather than a live call |
| GUI behavior | headless in `pkg/gui/` — the default expectation |
| Real-terminal rendering | extend a `scripts/test-*.sh` tmux script |
| Bug fix | a test that would have caught the bug |

- **Headless first.** Headless tests drive the real `Gui` on gocui's simulation screen. Poll for async results instead of sleeping; gocui's global state means these tests cannot run in parallel; read `Gui` state under `gui.mu`; assert concrete outcomes (selection, cursor, window contents, frame color), never "something changed".
- **Never trigger real side effects.** Stub browser/clipboard launchers before exercising `o`/`c`, and use the harness's quit helpers for quit keys.
- **Hermetic by default.** `make test` must never touch the network or need credentials; live Azure tests are opt-in via `LAZYAZURE_TEST_LIVE=1`.
- **Privacy is enforced by a test**, not by review: any `utils.Log()` call with identifiers or tokens fails the suite.

Harness API, rules, and tmux conventions: [docs/TUI_TESTING.md](docs/TUI_TESTING.md).

## gocui traps

- **ANSI codes do not work in view titles** — they render literally. Colors belong in view content, always reset with `\x1b[0m`.
- **Cursor**: set it with `v.SetCursor(x, y)`. Mixing `origin` with cursor math is the classic "arrow keys do nothing" bug.
- **Focus has one source of truth** (the active-panel field); changing it also requires refreshing panel titles/frame colors or the highlight won't follow.
- **Keybindings are per-view.** Globally available keys (quit, search, help) must be bound to every view, including the search input view.
- **Mouse**: list panels and the details panel use different click paths; a click should focus, select, and perform the Enter action.
- **Map iteration is random** — sort keys before rendering tags or properties.
- **List items** render name plus a gray suffix via the shared display helpers on the list item types.
- **Layout** accounts for frame borders; side panels align their bottoms with the details panel.

## Search

Two layers in `pkg/gui/panels/`: a filterable list (filters items) and a search input widget (invokes a callback per keystroke). The details panel does **not** filter — its search highlights matches and navigates between them, and clears when the selected resource changes.

**Search callbacks must never run under the lock** — that is the documented "search hangs" bug: copy state, unlock, then call.

## Caching and preloading

Three tiers (resource groups, resource lists, full resource details), sized by `LAZYAZURE_CACHE_SIZE` (default `medium`; table in README). Invariants:

- Preloading is **silent**: no UI updates, no spinners, and a failure is invisible to the user.
- Refresh (`r`) invalidates by scope: subscriptions → everything, resource groups → that subscription, resources → that resource group only.
- Background loads are bounded (bounded-concurrency semaphore) so Azure isn't rate-limited.
- Cache lookups happen on selection, before any API call.

## Azure SDK

- Always use a context timeout and run the call off the UI goroutine.
- Auth is `DefaultAzureCredential`; user identity comes from **JWT claim parsing**, not from `az` CLI calls — that is why the auth panel works with every credential type.
- API versions resolve from an embedded curated table first, then a global runtime cache. New commonly used resource types → `make update-api-versions`, review, commit.

## Debug logging and privacy

`utils.Log(...)` is a no-op unless `LAZYAZURE_DEBUG=1`. Log flow, timing, counts and error types — **never** UPNs, display names, tenant/object/subscription/resource IDs, search text, or tokens. Log presence (`hasSub=true`), indices, or counts instead.

## Vendored gocui

`go.mod` replaces gocui with `./vendor_gocui`; local patches (mouse buttons, ANSI bounds check) are also kept as a standalone patch file under `scripts/`. To pick up upstream: copy the new version over the vendored tree, reapply the patch file, test, then drop the `replace`.

## Common issues → fixes

| Symptom | Cause | Fix |
| --- | --- | --- |
| App hangs on navigation | lock held across a gocui call | release it before any UI call |
| Arrow keys dead in a panel | origin/cursor math mixed | set the cursor with plain view coordinates |
| Frame color doesn't follow focus | panel titles not refreshed | refresh them whenever focus moves |
| Ctrl+C does nothing | key not bound to the current view | bind quit to all views |
| Search hangs while typing | synchronous UI update from a handler | use the async update path |
| Search or timer callback deadlocks | callback invoked under the lock | copy state, unlock, then call |
| Cursor lost or off-screen after refresh | per-panel cursor/origin not restored | restore both, clamped to the visible height |

## Commit checklist

Do not commit until all of these hold:

- [ ] `make build` succeeds
- [ ] `make test` passes, and new/changed behavior has tests (see Testing)
- [ ] `gofmt -l .` prints nothing; `go mod tidy` clean
- [ ] No debug output outside the `LAZYAZURE_DEBUG` gate, and no sensitive values in `Log()` calls
- [ ] No new lock-held-across-UI patterns (see Concurrency and gocui)
- [ ] New dependency → license verified and **full license text** added to `THIRD-PARTY-NOTICES.txt` (transitive deps: URL only)
- [ ] User-facing change → `README.md` updated; testing approach change → `docs/TUI_TESTING.md` updated
- [ ] Conventional commit header (check `git log` for the style in use)

## Working agreements

- **Ask before assuming** on UI behavior, feature priority, architecture, or breaking changes.
- Test in a real terminal (Ghostty preferred); IDE consoles mis-render TUI apps.
- **Prefer invariants over inventories.** Describe the rule, not today's symbol, file list, count, or section number — that is what keeps this file from needing edits on every refactor. If a fact lives in the code or README, link it instead of copying it.
