package gui

// Headless error-path tests: API failures must be contained. The app should
// keep running, clear its loading state, leave the affected panel empty, and
// stay responsive. These use the fake client's injected errors.

import (
	"errors"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// assertResponsiveAndQuit proves the app still handles input and exits
// cleanly after an error - i.e. a failed API call cannot wedge the main loop.
func assertResponsiveAndQuit(t *testing.T, h *headlessGui) {
	t.Helper()
	h.pressKey(tcell.KeyTab) // any handled key proves the loop is alive
	h.onView(func() {
		h.gui.mu.RLock()
		loading := h.gui.loadingSubs || h.gui.loadingRGs || h.gui.loadingRes || h.gui.loadingUser
		h.gui.mu.RUnlock()
		if loading {
			t.Error("loading state stuck after API error")
		}
	})
	h.sendQuit()
	h.expectQuit()
}

func TestHeadlessSubscriptionsLoadError(t *testing.T) {
	client := newFakeClient(3, 4, 5)
	client.subsErr = errors.New("simulated API outage")

	h := newHeadlessGuiRaw(t, client)
	h.waitIdle()

	if n := h.gui.subList.Len(); n != 0 {
		t.Fatalf("subList.Len = %d, want 0 after a failed load", n)
	}
	if sub := h.selectedSub(); sub != nil {
		t.Fatalf("selectedSub = %v, want nil after a failed load", sub)
	}
	// Auth successes still populate the auth panel; the failure is isolated.
	h.waitFor("auth panel rendered", func() bool {
		return strings.Contains(strings.Join(h.viewLines("auth"), "\n"), "Test User")
	})
	assertResponsiveAndQuit(t, h)
}

func TestHeadlessResourceGroupsLoadError(t *testing.T) {
	client := newFakeClient(3, 4, 5)
	// Inject before start: the background preload would otherwise cache the
	// successful response and the Enter below would be served from cache.
	client.rgsErr = errors.New("simulated RG failure")
	h := newHeadlessGuiRaw(t, client)
	h.waitFor("subscriptions load", func() bool { return h.gui.subList.Len() == 3 })

	h.pressKey(tcell.KeyEnter) // load RGs for the first subscription
	h.waitIdle()

	if n := h.gui.rgList.Len(); n != 0 {
		t.Fatalf("rgList.Len = %d, want 0 after a failed RG load", n)
	}
	// Focus still moves to the RG panel so the user can retry with 'r'.
	if got := h.activePanel(); got != "resourcegroups" {
		t.Fatalf("activePanel = %q, want resourcegroups", got)
	}
	// The subscriptions list is unaffected by the RG failure.
	if n := h.gui.subList.Len(); n != 3 {
		t.Fatalf("subList.Len = %d, want 3 (unaffected)", n)
	}
	assertResponsiveAndQuit(t, h)
}

func TestHeadlessResourcesLoadError(t *testing.T) {
	client := newFakeClient(3, 4, 5)
	// Inject before start so the background resource preload cannot cache data.
	client.resErr = errors.New("simulated resources failure")
	h := newHeadlessGuiRaw(t, client)
	h.waitFor("subscriptions load", func() bool { return h.gui.subList.Len() == 3 })
	h.pressKey(tcell.KeyEnter) // RGs
	h.waitFor("resource groups load", func() bool { return h.gui.rgList.Len() == 4 })

	h.pressKey(tcell.KeyEnter) // resources
	h.waitIdle()

	if n := h.gui.resList.Len(); n != 0 {
		t.Fatalf("resList.Len = %d, want 0 after a failed resource load", n)
	}
	if got := h.activePanel(); got != "resources" {
		t.Fatalf("activePanel = %q, want resources", got)
	}
	if n := h.gui.rgList.Len(); n != 4 {
		t.Fatalf("rgList.Len = %d, want 4 (unaffected)", n)
	}
	assertResponsiveAndQuit(t, h)
}

func TestHeadlessResourceDetailsError(t *testing.T) {
	client := newFakeClient(3, 4, 5)
	h := newHeadlessGuiRaw(t, client)
	h.waitFor("subscriptions load", func() bool { return h.gui.subList.Len() == 3 })
	h.pressKey(tcell.KeyEnter) // RGs
	h.waitFor("resource groups load", func() bool { return h.gui.rgList.Len() == 4 })
	h.pressKey(tcell.KeyEnter) // resources
	h.waitFor("resources load", func() bool { return h.gui.resList.Len() == 5 })

	client.detailErr = errors.New("simulated details failure")
	h.pressKey(tcell.KeyEnter) // open details for the first resource
	h.waitIdle()

	// The resource stays selected from the list data and the main panel shows
	// its basic summary - a failed detail fetch must not blank the view.
	res := h.selectedRes()
	if res == nil {
		t.Fatal("selectedRes is nil after a failed details fetch; basic selection should remain")
	}
	if got := h.activePanel(); got != "main" {
		t.Fatalf("activePanel = %q, want main", got)
	}
	main := stripANSI(strings.Join(h.viewLines("main"), "\n"))
	if !strings.Contains(main, res.Name) {
		t.Fatalf("main panel does not show the resource name after a details error; got %q", main)
	}
	assertResponsiveAndQuit(t, h)
}

func TestHeadlessRefreshErrorKeepsExistingData(t *testing.T) {
	// A failed refresh must not wipe the list the user is looking at.
	client := newFakeClient(3, 4, 5)
	h := newHeadlessGui(t, client)
	h.waitIdle()

	client.subsErr = errors.New("simulated refresh failure")
	before := h.client.listSubsCalls.Load()
	h.typeText("r")
	h.waitFor("refresh attempted", func() bool { return h.client.listSubsCalls.Load() > before })
	h.waitIdle()

	if n := h.gui.subList.Len(); n != 3 {
		t.Fatalf("subList.Len = %d after a failed refresh, want 3 (data retained)", n)
	}
	if sub := h.selectedSub(); sub == nil || sub.Name != "alpha Sub" {
		t.Fatalf("selection = %v after a failed refresh, want alpha Sub", sub)
	}
	assertResponsiveAndQuit(t, h)
}
