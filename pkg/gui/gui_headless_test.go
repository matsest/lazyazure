package gui

// Headless behavior tests for the real Gui. These cover the risk areas called
// out in AGENTS.md → Common issues → fixes (navigation/cursor math, panel focus
// + frame colors, refresh cursor preservation, search callback flow, quit from
// every view) plus mouse support - with precise assertions, no tmux, no sleeps.

import (
	"regexp"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/jesseduffield/gocui"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// stripANSI removes color escape sequences so content assertions work on
// the visible text (main panel content is colorized).
func stripANSI(s string) string {
	return ansiRe.ReplaceAllString(s, "")
}

// assertPanelActive checks activePanel, focused view, and frame colors:
// the active panel's frame is green, all others white.
func assertPanelActive(t *testing.T, h *headlessGui, panel string) {
	t.Helper()
	if got := h.activePanel(); got != panel {
		t.Fatalf("activePanel = %q, want %q", got, panel)
	}
	if got := h.currentViewName(); got != panel {
		t.Fatalf("current view = %q, want %q", got, panel)
	}
	for _, p := range []string{"subscriptions", "resourcegroups", "resources", "main"} {
		want := gocui.ColorWhite
		if p == panel {
			want = gocui.ColorGreen
		}
		if got := h.frameColor(p); got != want {
			t.Errorf("frame color of %q = %v, want %v (active panel: %q)", p, got, want, panel)
		}
	}
}

func assertStatusContains(t *testing.T, h *headlessGui, want string) {
	t.Helper()
	lines := h.viewLines("status")
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, want) {
		t.Fatalf("status bar does not contain %q; got %q", want, joined)
	}
}

func TestHeadlessInitialRender(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	// All panels exist
	for _, name := range []string{"auth", "subscriptions", "resourcegroups", "resources", "main", "status"} {
		h.onView(func() {
			if _, err := h.g.View(name); err != nil {
				t.Errorf("view %q missing: %v", name, err)
			}
		})
	}

	assertPanelActive(t, h, "subscriptions")
	assertStatusContains(t, h, "Enter: Load RGs")

	// Subscriptions sorted case-insensitively despite unsorted input
	items := h.gui.subList.GetItems()
	want := []string{"alpha Sub", "Mid Sub", "Zulu Sub"}
	if len(items) != len(want) {
		t.Fatalf("got %d subscriptions, want %d", len(items), len(want))
	}
	for i, w := range want {
		if items[i].Name != w {
			t.Errorf("subscription[%d] = %q, want %q", i, items[i].Name, w)
		}
	}

	// First subscription selected by default, cursor at top
	if sub := h.selectedSub(); sub == nil || sub.Name != "alpha Sub" {
		t.Fatalf("default selection = %v, want alpha Sub", sub)
	}
	if idx := h.absIndex("subscriptions"); idx != 0 {
		t.Fatalf("initial cursor index = %d, want 0", idx)
	}

	// Auth panel shows the demo user
	auth := strings.Join(h.viewLines("auth"), "\n")
	if !strings.Contains(auth, "Test User") {
		t.Errorf("auth panel missing user display name; got %q", auth)
	}
}

func TestHeadlessSubscriptionNavigation(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	// Down moves selection and cursor together
	h.pressKey(tcell.KeyDown)
	if idx := h.absIndex("subscriptions"); idx != 1 {
		t.Fatalf("after Down: index = %d, want 1", idx)
	}
	if sub := h.selectedSub(); sub == nil || sub.Name != "Mid Sub" {
		t.Fatalf("after Down: selection = %v, want Mid Sub", sub)
	}

	// j/k are aliases for Down/Up
	h.typeText("j")
	if sub := h.selectedSub(); sub == nil || sub.Name != "Zulu Sub" {
		t.Fatalf("after j: selection = %v, want Zulu Sub", sub)
	}
	h.typeText("k")
	if sub := h.selectedSub(); sub == nil || sub.Name != "Mid Sub" {
		t.Fatalf("after k: selection = %v, want Mid Sub", sub)
	}

	// Up clamps at the top
	h.pressKey(tcell.KeyUp)
	h.pressKey(tcell.KeyUp)
	h.pressKey(tcell.KeyUp)
	if idx := h.absIndex("subscriptions"); idx != 0 {
		t.Fatalf("after Up×3 from index 1: index = %d, want 0 (clamped)", idx)
	}
	if sub := h.selectedSub(); sub == nil || sub.Name != "alpha Sub" {
		t.Fatalf("after clamped Up: selection = %v, want alpha Sub", sub)
	}

	// Down clamps at the bottom
	for i := 0; i < 10; i++ {
		h.pressKey(tcell.KeyDown)
	}
	if idx := h.absIndex("subscriptions"); idx != 2 {
		t.Fatalf("after Down×10: index = %d, want 2 (clamped at last item)", idx)
	}
	if sub := h.selectedSub(); sub == nil || sub.Name != "Zulu Sub" {
		t.Fatalf("after clamped Down: selection = %v, want Zulu Sub", sub)
	}
}

func TestHeadlessScrolling(t *testing.T) {
	// 30 subscriptions: the panel shows ~5 lines, so navigation must scroll.
	h := newHeadlessGui(t, newFakeClient(30, 4, 5))

	// Move beyond the visible area: origin must scroll, cursor stays in view
	for i := 0; i < 10; i++ {
		h.pressKey(tcell.KeyDown)
	}
	if idx := h.absIndex("subscriptions"); idx != 10 {
		t.Fatalf("after Down×10: absolute index = %d, want 10", idx)
	}
	if sub := h.selectedSub(); sub == nil || sub.Name != "sub-10" {
		t.Fatalf("after Down×10: selection = %v, want sub-10", sub)
	}
	h.onView(func() {
		v, _ := h.g.View("subscriptions")
		_, cy := v.Cursor()
		_, oy := v.Origin()
		_, innerH := v.InnerSize()
		if oy == 0 {
			t.Errorf("view did not scroll: origin y = 0 after 10 Downs")
		}
		if cy < 0 || cy >= innerH {
			t.Errorf("cursor y = %d outside visible height %d", cy, innerH)
		}
	})

	// Bottom clamp: many more Downs stop at the last item
	for i := 0; i < 40; i++ {
		h.pressKey(tcell.KeyDown)
	}
	if idx := h.absIndex("subscriptions"); idx != 29 {
		t.Fatalf("after Down×50: index = %d, want 29 (last item)", idx)
	}

	// PageUp moves back up by roughly a page; at the top the viewport stops
	// at origin 0 (page keys keep the cursor line, so selection = cursor line)
	prev := h.absIndex("subscriptions")
	h.pressKey(tcell.KeyPgUp)
	after := h.absIndex("subscriptions")
	if after >= prev {
		t.Fatalf("PageUp did not move up: %d -> %d", prev, after)
	}
	if prev-after < 3 {
		t.Fatalf("PageUp moved only %d items, expected roughly a page", prev-after)
	}
	for i := 0; i < 10; i++ {
		h.pressKey(tcell.KeyPgUp)
	}
	h.onView(func() {
		v, _ := h.g.View("subscriptions")
		if _, oy := v.Origin(); oy != 0 {
			t.Fatalf("after PageUp×11: origin y = %d, want 0 (viewport at top)", oy)
		}
	})

	// PageDown moves down by roughly a page and clamps at the bottom
	h.pressKey(tcell.KeyPgDn)
	if idx := h.absIndex("subscriptions"); idx < 3 {
		t.Fatalf("PageDown from top moved to %d, expected roughly a page", idx)
	}
	for i := 0; i < 10; i++ {
		h.pressKey(tcell.KeyPgDn)
	}
	if idx := h.absIndex("subscriptions"); idx != 29 {
		t.Fatalf("after PageDown×11: index = %d, want 29 (bottom clamp)", idx)
	}

	// Scrolling back up with Up returns to the exact top item
	for i := 0; i < 40; i++ {
		h.pressKey(tcell.KeyUp)
	}
	if idx := h.absIndex("subscriptions"); idx != 0 {
		t.Fatalf("after Up×40: index = %d, want 0", idx)
	}
	if sub := h.selectedSub(); sub == nil || sub.Name != "sub-00" {
		t.Fatalf("back at top: selection = %v, want sub-00", sub)
	}
}

func TestHeadlessEnterFlow(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	// Enter on subscription loads RGs and moves focus
	h.enterSubscriptions()
	assertPanelActive(t, h, "resourcegroups")
	assertStatusContains(t, h, "Enter: Load Resources")
	if n := h.gui.rgList.Len(); n != 4 {
		t.Fatalf("rgList.Len = %d, want 4", n)
	}
	if rg := h.selectedRG(); rg == nil || rg.Name != "rg-00" {
		t.Fatalf("default RG selection = %v, want rg-00 (sorted)", rg)
	}

	// Enter on RG loads resources and moves focus
	h.enterResourceGroups()
	assertPanelActive(t, h, "resources")
	assertStatusContains(t, h, "Enter: View Details")
	if n := h.gui.resList.Len(); n != 5 {
		t.Fatalf("resList.Len = %d, want 5", n)
	}

	// Enter on resource loads full details into the main panel
	h.enterResources()
	assertPanelActive(t, h, "main")
	assertStatusContains(t, h, "Tab: Back to List")
	res := h.selectedRes()
	if res == nil || res.Name != "res-00" {
		t.Fatalf("selected resource = %v, want res-00", res)
	}
	if res.Properties == nil {
		t.Fatal("full resource details not loaded (Properties nil)")
	}
	main := stripANSI(strings.Join(h.viewLines("main"), "\n"))
	if !strings.Contains(main, "res-00") {
		t.Errorf("main panel does not show resource name; got %q", main)
	}
}

func TestHeadlessPanelCycling(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	// Tab cycles forward: subs -> rgs -> resources -> main -> subs
	forward := []string{"resourcegroups", "resources", "main", "subscriptions"}
	for _, want := range forward {
		h.pressKey(tcell.KeyTab)
		assertPanelActive(t, h, want)
	}

	// Shift+Tab (Backtab) cycles in reverse
	reverse := []string{"main", "resources", "resourcegroups", "subscriptions"}
	for _, want := range reverse {
		h.pressKey(tcell.KeyBacktab)
		assertPanelActive(t, h, want)
	}

	// Rapid switching: 8 Tabs = 2 full cycles, back at subscriptions
	for i := 0; i < 8; i++ {
		h.pressKey(tcell.KeyTab)
	}
	assertPanelActive(t, h, "subscriptions")
	assertStatusContains(t, h, "Enter: Load RGs")
}

func TestHeadlessRefreshPreservesSubscriptionSelection(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))
	h.waitIdle()

	// Select the third subscription
	h.pressKey(tcell.KeyDown)
	h.pressKey(tcell.KeyDown)
	saved := h.selectedSub()
	if saved == nil || saved.Name != "Zulu Sub" {
		t.Fatalf("setup: selection = %v, want Zulu Sub", saved)
	}
	before := h.client.listSubsCalls.Load()

	h.typeText("r")
	h.waitFor("subscriptions reload", func() bool {
		return h.client.listSubsCalls.Load() > before
	})
	h.waitIdle()

	if got := h.selectedSub(); got == nil || got.ID != saved.ID {
		t.Fatalf("after refresh: selection = %v, want %v (preserved)", got, saved)
	}
	if idx := h.absIndex("subscriptions"); idx != 2 {
		t.Fatalf("after refresh: cursor index = %d, want 2 (preserved)", idx)
	}
}

func TestHeadlessRefreshRestoresScrolledSelection(t *testing.T) {
	// Regression: refresh must restore a selection that requires scrolling,
	// with the cursor inside the visible area (frame borders excluded).
	h := newHeadlessGui(t, newFakeClient(30, 4, 5))
	h.waitIdle()

	for i := 0; i < 10; i++ {
		h.pressKey(tcell.KeyDown)
	}
	saved := h.selectedSub()
	if saved == nil || saved.Name != "sub-10" {
		t.Fatalf("setup: selection = %v, want sub-10", saved)
	}
	before := h.client.listSubsCalls.Load()

	h.typeText("r")
	h.waitFor("subscriptions reload", func() bool {
		return h.client.listSubsCalls.Load() > before
	})
	h.waitIdle()

	if idx := h.absIndex("subscriptions"); idx != 10 {
		t.Fatalf("after refresh: absolute index = %d, want 10 (preserved)", idx)
	}
	if got := h.selectedSub(); got == nil || got.ID != saved.ID {
		t.Fatalf("after refresh: selection = %v, want %v", got, saved)
	}
	h.onView(func() {
		v, _ := h.g.View("subscriptions")
		_, cy := v.Cursor()
		_, innerH := v.InnerSize()
		if cy < 0 || cy >= innerH {
			t.Fatalf("after refresh: cursor y = %d outside visible height %d", cy, innerH)
		}
	})
}

func TestHeadlessRefreshPreservesRGSelectionAndScope(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))
	h.enterSubscriptions()
	h.waitIdle()

	// Select the third resource group
	h.pressKey(tcell.KeyDown)
	h.pressKey(tcell.KeyDown)
	savedRG := h.selectedRG()
	savedSub := h.selectedSub()
	if savedRG == nil || savedRG.Name != "rg-02" {
		t.Fatalf("setup: RG selection = %v, want rg-02", savedRG)
	}
	subsCallsBefore := h.client.listSubsCalls.Load()
	rgCallsBefore := h.client.listRGsCalls.Load()

	h.typeText("r")
	h.waitFor("RG reload", func() bool {
		return h.client.listRGsCalls.Load() > rgCallsBefore
	})
	h.waitIdle()

	if got := h.selectedRG(); got == nil || got.ID != savedRG.ID {
		t.Fatalf("after RG refresh: selection = %v, want %v (preserved)", got, savedRG)
	}
	if idx := h.absIndex("resourcegroups"); idx != 2 {
		t.Fatalf("after RG refresh: cursor index = %d, want 2 (preserved)", idx)
	}
	// Refresh scoping: RG refresh must not reload subscriptions
	if got := h.client.listSubsCalls.Load(); got != subsCallsBefore {
		t.Errorf("RG refresh reloaded subscriptions: calls %d -> %d", subsCallsBefore, got)
	}
	if got := h.selectedSub(); got == nil || got.ID != savedSub.ID {
		t.Errorf("RG refresh changed subscription selection: %v -> %v", savedSub, got)
	}
}

func TestHeadlessRefreshPreservesResourceSelection(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 30))
	h.enterSubscriptions()
	h.enterResourceGroups()
	h.waitIdle()

	// Move to the fourth resource
	for i := 0; i < 3; i++ {
		h.pressKey(tcell.KeyDown)
	}
	saved := h.selectedRes()
	if saved == nil || saved.Name != "res-03" {
		t.Fatalf("setup: resource selection = %v, want res-03", saved)
	}
	before := h.client.listResCalls.Load()

	h.typeText("r")
	h.waitFor("resources reload", func() bool {
		return h.client.listResCalls.Load() > before
	})
	h.waitIdle()

	if got := h.selectedRes(); got == nil || got.ID != saved.ID {
		t.Fatalf("after resources refresh: selection = %v, want %v (preserved)", got, saved)
	}
	if idx := h.absIndex("resources"); idx != 3 {
		t.Fatalf("after resources refresh: cursor index = %d, want 3 (preserved)", idx)
	}
}

func TestHeadlessListSearch(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	// '/' activates search: the search view appears and takes focus
	h.typeText("/")
	h.waitFor("search view to appear", func() bool {
		_, err := h.g.View("search")
		return err == nil
	})
	if got := h.currentViewName(); got != "search" {
		t.Fatalf("search active: current view = %q, want search", got)
	}

	// Typing filters the list in real time
	h.typeText("mid")
	h.waitFor("filter to apply", func() bool { return h.gui.subList.Len() == 1 })
	if item, ok := h.gui.subList.Get(0); !ok || item.Name != "Mid Sub" {
		t.Fatalf("filtered item = %v, want Mid Sub", item)
	}

	// Backspace widens the filter again
	h.pressKey(tcell.KeyBackspace2)
	h.pressKey(tcell.KeyBackspace2)
	h.pressKey(tcell.KeyBackspace2)
	h.waitFor("filter cleared by backspace", func() bool { return h.gui.subList.Len() == 3 })

	// Escape cancels search: the search view disappears AND the filter is
	// cleared (a queued filter update must not outlive the cancel).
	h.typeText("zu")
	h.waitFor("zu filter", func() bool { return h.gui.subList.Len() == 1 })
	h.pressKey(tcell.KeyEsc)
	h.waitFor("search view removed", func() bool {
		_, err := h.g.View("search")
		return err != nil
	})
	h.waitFor("filter cleared by cancel", func() bool { return h.gui.subList.Len() == 3 })
	assertPanelActive(t, h, "subscriptions")

	// Enter confirms: filter persists after the search view closes
	h.typeText("/")
	h.waitFor("search view again", func() bool {
		_, err := h.g.View("search")
		return err == nil
	})
	h.typeText("mid")
	h.waitFor("mid filter", func() bool { return h.gui.subList.Len() == 1 })
	h.pressKey(tcell.KeyEnter)
	h.waitFor("search view closed after confirm", func() bool {
		_, err := h.g.View("search")
		return err != nil
	})
	if n := h.gui.subList.Len(); n != 1 {
		t.Fatalf("after confirm: subList.Len = %d, want 1 (filter kept)", n)
	}
	assertStatusContains(t, h, "Filter:")

	// Liveness: the app still responds after search (no callback deadlock)
	h.pressKey(tcell.KeyEsc) // clear filter
	h.waitFor("filter cleared", func() bool { return h.gui.subList.Len() == 3 })
	h.pressKey(tcell.KeyDown)
	if sub := h.selectedSub(); sub == nil || sub.Name != "Mid Sub" {
		t.Fatalf("navigation after search broken: selection = %v, want Mid Sub", sub)
	}
}

// TestHeadlessSearchCancelDropsQueuedFilterUpdate is a regression test for a
// race where a filter update queued by a keystroke (the search input handlers
// used to defer the apply with UpdateAsync) ran after Escape had cancelled the
// search, leaving the list filtered with no search UI to explain or clear it.
//
// A keystroke and the cancel are processed in the same turn of the event loop
// here, which is exactly the ordering a fast typist or a laggy terminal can
// produce: deferred work must not outlive the cancel.
func TestHeadlessSearchCancelDropsQueuedFilterUpdate(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	h.typeText("/")
	h.waitFor("search view to appear", func() bool {
		_, err := h.g.View("search")
		return err == nil
	})

	h.onView(func() {
		v := h.g.CurrentView()
		h.gui.searchBar.HandleRune('z')
		h.gui.searchBar.HandleRune('u')
		if err := h.gui.onSearchEscapeUnified(h.g, v); err != nil {
			t.Errorf("Escape handler failed: %v", err)
			return
		}
		if n := h.gui.subList.Len(); n != 3 {
			t.Errorf("inside cancel turn: subList.Len = %d, want 3", n)
		}
	})

	// Let the loop run anything queued before the cancel, then assert the
	// filter did not come back.
	h.syncEvents()
	if n := h.gui.subList.Len(); n != 3 {
		t.Fatalf("queued filter update outlived cancel: subList.Len = %d, want 3 (filterText=%q)",
			n, h.gui.subList.GetFilterText())
	}
	if h.gui.subList.IsFiltering() {
		t.Fatalf("subList still filtering after cancel: %q", h.gui.subList.GetFilterText())
	}
	h.onView(func() {
		if _, err := h.g.View("search"); err == nil {
			t.Error("search view still present after cancel")
		}
	})
}

func TestHeadlessMainPanelSearch(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))
	h.enterSubscriptions()
	h.enterResourceGroups()
	h.enterResources()

	// '/' in main panel starts highlight search
	h.typeText("/")
	h.waitFor("main search view", func() bool {
		_, err := h.g.View("search")
		return err == nil
	})
	h.typeText("res")
	h.waitFor("matches found", func() bool {
		return h.gui.mainPanelSearch.GetMatchCount() > 0
	})
	if !h.gui.mainPanelSearch.IsActive() {
		t.Fatal("main panel search not active after typing")
	}

	// n/N navigate between matches
	total := h.gui.mainPanelSearch.GetMatchCount()
	if total < 2 {
		t.Fatalf("expected multiple matches for 'res', got %d", total)
	}
	start, _ := h.gui.mainPanelSearch.GetCurrentMatch()
	h.pressKey(tcell.KeyEnter) // confirm search input, keep highlights
	h.waitFor("search input confirmed", func() bool {
		_, err := h.g.View("search")
		return err != nil
	})
	h.typeText("n")
	next, _ := h.gui.mainPanelSearch.GetCurrentMatch()
	if next == start {
		t.Fatalf("n did not advance match: still %d", next)
	}
	h.typeText("N")
	back, _ := h.gui.mainPanelSearch.GetCurrentMatch()
	if back != start {
		t.Fatalf("N did not return to previous match: %d, want %d", back, start)
	}

	// Escape clears highlights
	h.pressKey(tcell.KeyEsc)
	if h.gui.mainPanelSearch.IsActive() {
		t.Fatal("main panel search still active after Escape")
	}
}

func TestHeadlessQuitFromEveryPanel(t *testing.T) {
	panels := []struct {
		name  string
		setup func(h *headlessGui)
	}{
		{"subscriptions", func(h *headlessGui) {}},
		{"resourcegroups", func(h *headlessGui) { h.pressKey(tcell.KeyTab) }},
		{"resources", func(h *headlessGui) { h.pressKey(tcell.KeyTab); h.pressKey(tcell.KeyTab) }},
		{"main", func(h *headlessGui) { h.pressKey(tcell.KeyTab); h.pressKey(tcell.KeyTab); h.pressKey(tcell.KeyTab) }},
		{"search", func(h *headlessGui) { h.typeText("/") }},
	}
	for _, p := range panels {
		t.Run(p.name, func(t *testing.T) {
			h := newHeadlessGui(t, newFakeClient(3, 4, 5))
			p.setup(h)
			h.sendQuit()
			h.expectQuit()
		})
	}

	t.Run("q from subscriptions", func(t *testing.T) {
		h := newHeadlessGui(t, newFakeClient(3, 4, 5))
		h.injectRune('q')
		h.expectQuit()
	})

	t.Run("q during search types instead of quitting", func(t *testing.T) {
		h := newHeadlessGui(t, newFakeClient(3, 4, 5))
		h.typeText("/")
		h.waitFor("search view", func() bool {
			_, err := h.g.View("search")
			return err == nil
		})
		h.typeText("q")
		// 'q' must be treated as search input, not quit. Read the search bar
		// on the main loop: gui.searchBar is reassigned there by startSearch.
		h.waitFor("q typed into search", func() bool {
			var text string
			h.onView(func() {
				if h.gui.searchBar != nil {
					text = h.gui.searchBar.GetText()
				}
			})
			return text == "q"
		})
		select {
		case <-h.done:
			t.Fatal("app quit on 'q' while searching - quit binding leaked into search view")
		default:
		}
	})
}

func TestHeadlessMouseClickSelectsAndLoads(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))
	h.enterSubscriptions() // focus resourcegroups, RGs loaded
	h.waitIdle()

	// Click the third RG line: frame border + 2 -> content line index 2
	x0, y0 := h.viewPosition("resourcegroups")
	h.click(x0+2, y0+1+2)

	h.waitFor("resources loaded via click", func() bool { return h.gui.resList.Len() > 0 })
	if got := h.activePanel(); got != "resources" {
		t.Fatalf("after RG click: activePanel = %q, want resources (click triggers Enter action)", got)
	}
	if rg := h.selectedRG(); rg == nil || rg.Name != "rg-02" {
		t.Fatalf("after click on line 2: selectedRG = %v, want rg-02", rg)
	}
}

func TestHeadlessMouseClickMainTab(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))
	h.enterSubscriptions()
	h.enterResourceGroups()
	h.enterResources() // focus main, Summary tab active

	// Click the JSON tab on the main panel's top frame.
	// Tab layout (view-relative): "Summary" at 2..8, separator 9..11, "JSON" at 12..15.
	x0, y0 := h.viewPosition("main")
	h.click(x0+14, y0)

	h.waitFor("JSON tab selected", func() bool {
		h.gui.mu.RLock()
		defer h.gui.mu.RUnlock()
		return h.gui.tabIndex == 1
	})
	if got := h.activePanel(); got != "main" {
		t.Fatalf("after tab click: activePanel = %q, want main", got)
	}
	// JSON view content should contain the resource name as a JSON key/value
	main := stripANSI(strings.Join(h.viewLines("main"), "\n"))
	if !strings.Contains(main, "\"name\"") && !strings.Contains(main, "res-00") {
		t.Errorf("JSON tab content unexpected: %q", main)
	}
}

func TestHeadlessVersionDisplay(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	// Pre-set the cached latest version so '?' does not hit the network.
	h.onView(func() {
		h.gui.mu.Lock()
		h.gui.latestVersion = "v9.9.9"
		h.gui.mu.Unlock()
	})

	h.typeText("?")
	h.waitFor("version shown in status", func() bool {
		lines := h.viewLines("status")
		return strings.Contains(strings.Join(lines, "\n"), "v9.9.9")
	})

	// Escape clears the version display
	h.pressKey(tcell.KeyEsc)
	h.waitFor("version display cleared", func() bool {
		h.gui.mu.RLock()
		defer h.gui.mu.RUnlock()
		return !h.gui.showingVersion
	})
}
