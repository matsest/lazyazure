package gui

// Headless TUI test harness.
//
// These tests run the REAL Gui (same wiring as Run(), via runWithGui) against
// a gocui simulation screen (gocui.NewGuiOpts{Headless: true}) with a fast,
// deterministic fake Azure client. Keys and mouse events are injected through
// gocui's PlayRecording channels, so tests exercise the actual keybindings,
// event loop, navigation handlers, and async loading paths - in milliseconds,
// with precise assertions instead of tmux screen-diff heuristics.
//
// Synchronization rules:
//   - Injected input: pressKey/typeText/click return only once the input AND
//     the user events it queued (Update/UpdateAsync) have been processed.
//   - Async results: poll state with waitFor (never fixed sleeps).
//   - View reads/writes: inside onView (gocui.Update), which doubles as a
//     deadlock detector: a hung main loop fails the test after 3s.
//   - Gui state reads: under gui.mu (RLock).
//
// Tests must NOT use t.Parallel(): gocui keeps a package-global Screen.

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/gdamore/tcell/v2"
	"github.com/jesseduffield/gocui"
	"github.com/matsest/lazyazure/pkg/domain"
)

const (
	headlessWidth  = 120
	headlessHeight = 40
	// headlessTimeout bounds every wait; a deadlock or hung loop fails fast.
	headlessTimeout = 3 * time.Second
)

// fakeClient implements AzureClient + AzureClientFactory with deterministic
// data and no latency. Input slices are deliberately unsorted so tests also
// verify the GUI's sorting. Call counters let tests assert refresh scoping.
type fakeClient struct {
	subs []*domain.Subscription
	rgs  map[string][]*domain.ResourceGroup // keyed by subscription ID
	res  map[string][]*domain.Resource      // keyed by resource group ID

	listSubsCalls atomic.Int64
	listRGsCalls  atomic.Int64
	listResCalls  atomic.Int64
	getResCalls   atomic.Int64

	// Optional injected failures, set before the GUI starts (or before the
	// triggering action). Nil means success.
	subsErr   error
	rgsErr    error
	resErr    error
	detailErr error
}

// newFakeClient builds a client with subCount subscriptions, rgCount resource
// groups per subscription, and resCount resources per resource group.
// With subCount == 3 the subscriptions get distinctive names for search tests.
func newFakeClient(subCount, rgCount, resCount int) *fakeClient {
	c := &fakeClient{
		rgs: make(map[string][]*domain.ResourceGroup),
		res: make(map[string][]*domain.Resource),
	}

	for i := subCount - 1; i >= 0; i-- { // reverse order: GUI must sort
		var name string
		if subCount == 3 {
			name = []string{"alpha Sub", "Mid Sub", "Zulu Sub"}[i]
		} else {
			name = fmt.Sprintf("sub-%02d", i)
		}
		subID := fmt.Sprintf("/subscriptions/sub-%02d", i)
		c.subs = append(c.subs, &domain.Subscription{
			ID: subID, Name: name, State: "Enabled", TenantID: "tenant-1",
		})

		for j := rgCount - 1; j >= 0; j-- {
			rgName := fmt.Sprintf("rg-%02d", j)
			rgID := subID + "/resourceGroups/" + rgName
			c.rgs[subID] = append(c.rgs[subID], &domain.ResourceGroup{
				ID: rgID, Name: rgName, Location: "westeurope",
				ProvisioningState: "Succeeded", SubscriptionID: subID,
			})

			for k := resCount - 1; k >= 0; k-- {
				resName := fmt.Sprintf("res-%02d", k)
				resID := rgID + "/providers/Microsoft.Storage/storageAccounts/" + resName
				c.res[rgID] = append(c.res[rgID], &domain.Resource{
					ID: resID, Name: resName,
					Type:          "Microsoft.Storage/storageAccounts",
					Location:      "westeurope",
					ResourceGroup: rgName, SubscriptionID: subID,
				})
			}
		}
	}
	return c
}

func (c *fakeClient) GetUserInfo(ctx context.Context) (*domain.User, error) {
	return &domain.User{
		DisplayName:       "Test User",
		UserPrincipalName: "test@example.com",
		TenantID:          "tenant-1",
		Type:              "user",
	}, nil
}

func (c *fakeClient) VerifyAuthentication(ctx context.Context) error { return nil }

func (c *fakeClient) Credential() azcore.TokenCredential { return nil }

func (c *fakeClient) NewSubscriptionsClient() (SubscriptionsClient, error) {
	return &fakeSubClient{c: c}, nil
}

func (c *fakeClient) NewResourceGroupsClient(subscriptionID string) (ResourceGroupsClient, error) {
	return &fakeRGClient{c: c, subID: subscriptionID}, nil
}

func (c *fakeClient) NewResourcesClient(subscriptionID string) (ResourcesClient, error) {
	return &fakeResClient{c: c, subID: subscriptionID}, nil
}

type fakeSubClient struct{ c *fakeClient }

func (f *fakeSubClient) ListSubscriptions(ctx context.Context) ([]*domain.Subscription, error) {
	f.c.listSubsCalls.Add(1)
	if f.c.subsErr != nil {
		return nil, f.c.subsErr
	}
	return f.c.subs, nil
}

type fakeRGClient struct {
	c     *fakeClient
	subID string
}

func (f *fakeRGClient) ListResourceGroups(ctx context.Context) ([]*domain.ResourceGroup, error) {
	f.c.listRGsCalls.Add(1)
	if f.c.rgsErr != nil {
		return nil, f.c.rgsErr
	}
	return f.c.rgs[f.subID], nil
}

type fakeResClient struct {
	c     *fakeClient
	subID string
}

func (f *fakeResClient) ListResourcesByResourceGroup(ctx context.Context, resourceGroupName string) ([]*domain.Resource, error) {
	f.c.listResCalls.Add(1)
	if f.c.resErr != nil {
		return nil, f.c.resErr
	}
	rgID := f.subID + "/resourceGroups/" + resourceGroupName
	return f.c.res[rgID], nil
}

func (f *fakeResClient) GetResource(ctx context.Context, resourceID string, resourceType string) (*domain.Resource, error) {
	f.c.getResCalls.Add(1)
	if f.c.detailErr != nil {
		return nil, f.c.detailErr
	}
	for _, resources := range f.c.res {
		for _, r := range resources {
			if r.ID == resourceID {
				// Return a copy with full properties, like the real API would.
				full := *r
				full.Properties = map[string]interface{}{
					"provisioningState": "Succeeded",
					"kind":              "StorageV2",
				}
				full.Tags = map[string]string{"env": "test"}
				return &full, nil
			}
		}
	}
	return nil, fmt.Errorf("resource not found")
}

// headlessGui bundles a running Gui with its simulation screen and helpers.
type headlessGui struct {
	t       *testing.T
	gui     *Gui
	g       *gocui.Gui
	client  *fakeClient
	loopErr chan error
	done    chan struct{}
	// syncCount is incremented by the sentinel key handler on the main loop.
	// Because the sentinel travels through the same event poller FIFO as
	// injected keys/mouse events, its handler running proves all previously
	// injected events were fully processed.
	syncCount atomic.Int64
}

// newHeadlessGui starts the real Gui wiring (runWithGui) on a simulation
// screen and waits for the initial data load. Cleanup quits the loop and
// releases the event poller; it runs even when the test fails.
func newHeadlessGui(t *testing.T, client *fakeClient) *headlessGui {
	t.Helper()

	h := newHeadlessGuiRaw(t, client)

	// Wait for initial load: subscriptions listed AND rendered. SetItems
	// happens before the UpdateAsync that renders the panel and resets the
	// cursor, so waiting on Len() alone races with that cursor reset.
	h.waitFor("initial subscriptions load", func() bool {
		return h.gui.subList.Len() == len(client.subs)
	})
	h.waitFor("subscriptions panel rendered", func() bool {
		return len(h.viewLines("subscriptions")) >= len(client.subs)
	})
	h.waitFor("user info load", func() bool {
		h.gui.mu.RLock()
		defer h.gui.mu.RUnlock()
		return h.gui.currentUser != nil
	})
	return h
}

// newHeadlessGuiRaw starts the GUI and returns immediately after wiring it up,
// without waiting for any initial data. Use it when the first load fails (so
// there is no success state to wait for) and drive waits explicitly.
func newHeadlessGuiRaw(t *testing.T, client *fakeClient) *headlessGui {
	t.Helper()

	g, err := gocui.NewGui(gocui.NewGuiOpts{
		OutputMode:    gocui.OutputTrue,
		Headless:      true,
		PlayRecording: true,
		Width:         headlessWidth,
		Height:        headlessHeight,
	})
	if err != nil {
		t.Fatalf("failed to create headless gocui: %v", err)
	}

	gui, err := NewGui(client, client, VersionInfo{Version: "v9.9.9", Commit: "testcommit"})
	if err != nil {
		t.Fatalf("NewGui failed: %v", err)
	}

	h := &headlessGui{
		t: t, gui: gui, g: g, client: client,
		loopErr: make(chan error, 1),
		done:    make(chan struct{}),
	}

	// Sentinel key for event synchronization. Registered before the loop
	// starts (SetKeybinding is not safe to call concurrently with the loop).
	// F12 is not bound by the application.
	if err := g.SetKeybinding("", gocui.KeyF12, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
		h.syncCount.Add(1)
		return nil
	}); err != nil {
		t.Fatalf("failed to register sync sentinel keybinding: %v", err)
	}

	go func() {
		h.loopErr <- gui.runWithGui(g)
		close(h.done)
	}()

	t.Cleanup(func() { h.close() })

	return h
}

// close quits the main loop (if still running) and unblocks the event poller
// so it can observe g.stop and exit.
func (h *headlessGui) close() {
	h.t.Helper()
	select {
	case <-h.done:
		// Main loop already returned (e.g. quit tests).
	default:
		h.injectKey(&gocui.TcellKeyEventWrapper{Key: tcell.KeyCtrlC})
		select {
		case <-h.done:
		case <-time.After(headlessTimeout):
			h.t.Error("main loop did not exit after Ctrl+C (possible deadlock)")
		}
	}
	// The poller goroutine blocks on ReplayedEvents; feed it one event so it
	// loops around, sees the closed stop channel, and exits.
	select {
	case h.g.ReplayedEvents.Keys <- &gocui.TcellKeyEventWrapper{Key: tcell.KeyRune, Ch: 'x'}:
	default:
	}
}

// waitFor polls cond until it holds or the timeout expires. This is the only
// sanctioned way to wait for async results - never fixed sleeps.
func (h *headlessGui) waitFor(desc string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(headlessTimeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("timed out waiting for %s", desc)
}

// onView runs f on the main loop (via gocui.Update) and fails the test if the
// loop does not process it in time - a hung/deadlocked loop cannot pass.
func (h *headlessGui) onView(f func()) {
	h.t.Helper()
	done := make(chan struct{})
	h.g.Update(func(*gocui.Gui) error {
		f()
		close(done)
		return nil
	})
	select {
	case <-done:
	case <-time.After(headlessTimeout):
		h.t.Fatal("gocui Update not processed in time - possible deadlock or hung main loop")
	}
}

// syncEvents waits until all previously injected input has been processed AND
// the state changes those handlers queued have been applied. Two barriers are
// required:
//
//  1. A sentinel key through the same event poller FIFO as all injected input.
//     Its handler running proves every earlier key/mouse event was handled.
//  2. An Update round-trip afterwards. Handlers may defer work with
//     UpdateAsync, whose callbacks travel on a separate channel, and gocui's
//     processRemainingEvents drains the key and user-event channels in a
//     random select order. A user event queued by an earlier handler can
//     therefore still be pending when the sentinel key runs. By the time the
//     sentinel handler runs, every such UpdateAsync send has completed (the
//     sends are synchronous on the main loop), so those user events are ahead
//     of this Update in the same FIFO: waiting for it proves they ran.
func (h *headlessGui) syncEvents() {
	h.t.Helper()
	start := h.syncCount.Load()
	h.injectKey(&gocui.TcellKeyEventWrapper{Key: tcell.KeyF12})
	deadline := time.Now().Add(headlessTimeout)
	for h.syncCount.Load() <= start {
		if time.Now().After(deadline) {
			h.t.Fatal("event sync timed out - main loop not processing events (possible deadlock)")
		}
		time.Sleep(200 * time.Microsecond)
	}
	h.drainUserEvents()
}

// drainUserEvents blocks until every user event (Update/UpdateAsync) queued
// before this call has run. Only safe once the input poller is synchronized
// (see syncEvents): an Update barrier alone can overtake keys still queued in
// the poller.
func (h *headlessGui) drainUserEvents() {
	h.t.Helper()
	done := make(chan struct{})
	h.g.Update(func(*gocui.Gui) error {
		close(done)
		return nil
	})
	select {
	case <-done:
	case <-time.After(headlessTimeout):
		h.t.Fatal("user-event queue did not drain in time - possible deadlock or hung main loop")
	}
}

// injectKey sends a key event, failing if the loop stops consuming events.
func (h *headlessGui) injectKey(ev *gocui.TcellKeyEventWrapper) {
	h.t.Helper()
	select {
	case h.g.ReplayedEvents.Keys <- ev:
	case <-time.After(headlessTimeout):
		h.t.Fatal("key injection timed out - main loop not consuming events")
	}
}

func (h *headlessGui) pressKey(key tcell.Key) {
	h.t.Helper()
	h.injectKey(&gocui.TcellKeyEventWrapper{Key: key})
	h.syncEvents()
}

func (h *headlessGui) injectRune(ch rune) {
	h.t.Helper()
	h.injectKey(&gocui.TcellKeyEventWrapper{Key: tcell.KeyRune, Ch: ch})
}

func (h *headlessGui) typeText(s string) {
	h.t.Helper()
	for _, ch := range s {
		h.injectRune(ch)
	}
	h.syncEvents()
}

// sendQuit injects Ctrl+C WITHOUT a barrier: the loop exits on this event,
// so a barrier would never complete. Use expectQuit afterwards.
func (h *headlessGui) sendQuit() {
	h.t.Helper()
	h.injectKey(&gocui.TcellKeyEventWrapper{Key: tcell.KeyCtrlC})
}

// click injects a left-button press+release at screen coordinates.
func (h *headlessGui) click(x, y int) {
	h.t.Helper()
	for _, buttons := range []tcell.ButtonMask{tcell.ButtonPrimary, tcell.ButtonNone} {
		ev := &gocui.TcellMouseEventWrapper{X: x, Y: y, ButtonMask: buttons}
		select {
		case h.g.ReplayedEvents.MouseEvents <- ev:
		case <-time.After(headlessTimeout):
			h.t.Fatal("mouse injection timed out - main loop not consuming events")
		}
	}
	h.syncEvents()
}

// activePanel returns the focused panel name (thread-safe).
func (h *headlessGui) activePanel() string {
	h.gui.mu.RLock()
	defer h.gui.mu.RUnlock()
	return h.gui.activePanel
}

// selectedSub/selectedRG/selectedRes return current selections (thread-safe).
func (h *headlessGui) selectedSub() *domain.Subscription {
	h.gui.mu.RLock()
	defer h.gui.mu.RUnlock()
	return h.gui.selectedSub
}

func (h *headlessGui) selectedRG() *domain.ResourceGroup {
	h.gui.mu.RLock()
	defer h.gui.mu.RUnlock()
	return h.gui.selectedRG
}

func (h *headlessGui) selectedRes() *domain.Resource {
	h.gui.mu.RLock()
	defer h.gui.mu.RUnlock()
	return h.gui.selectedRes
}

// cursorPos returns the cursor of a view, read on the main loop.
func (h *headlessGui) cursorPos(viewName string) (x, y int) {
	h.t.Helper()
	h.onView(func() {
		v, err := h.g.View(viewName)
		if err != nil {
			h.t.Errorf("view %q not found: %v", viewName, err)
			return
		}
		x, y = v.Cursor()
	})
	return x, y
}

// absIndex returns origin+cursor: the absolute selected list index.
func (h *headlessGui) absIndex(viewName string) int {
	h.t.Helper()
	var idx int
	h.onView(func() {
		v, err := h.g.View(viewName)
		if err != nil {
			h.t.Errorf("view %q not found: %v", viewName, err)
			return
		}
		_, cy := v.Cursor()
		_, oy := v.Origin()
		idx = oy + cy
	})
	return idx
}

// viewLines returns the full buffer lines of a view, read on the main loop.
func (h *headlessGui) viewLines(viewName string) []string {
	h.t.Helper()
	var lines []string
	h.onView(func() {
		v, err := h.g.View(viewName)
		if err != nil {
			h.t.Errorf("view %q not found: %v", viewName, err)
			return
		}
		lines = v.BufferLines()
	})
	return lines
}

// frameColor returns a view's frame color, read on the main loop.
func (h *headlessGui) frameColor(viewName string) gocui.Attribute {
	h.t.Helper()
	var color gocui.Attribute
	h.onView(func() {
		v, err := h.g.View(viewName)
		if err != nil {
			h.t.Errorf("view %q not found: %v", viewName, err)
			return
		}
		color = v.FrameColor
	})
	return color
}

// currentViewName returns the focused gocui view, read on the main loop.
func (h *headlessGui) currentViewName() string {
	h.t.Helper()
	var name string
	h.onView(func() {
		v := h.g.CurrentView()
		if v != nil {
			name = v.Name()
		}
	})
	return name
}

// viewPosition returns the screen coordinates (x0, y0) of a view.
func (h *headlessGui) viewPosition(viewName string) (x0, y0 int) {
	h.t.Helper()
	h.onView(func() {
		v, err := h.g.View(viewName)
		if err != nil {
			h.t.Errorf("view %q not found: %v", viewName, err)
			return
		}
		x0, y0, _, _ = v.Dimensions()
	})
	return x0, y0
}

// enterSubscriptions presses Enter on the subscriptions panel and waits for
// resource groups to load (focus moves to resourcegroups).
func (h *headlessGui) enterSubscriptions() {
	h.t.Helper()
	h.pressKey(tcell.KeyEnter)
	h.waitFor("resource groups load", func() bool { return h.gui.rgList.Len() > 0 })
}

// enterResourceGroups presses Enter on the RG panel and waits for resources.
func (h *headlessGui) enterResourceGroups() {
	h.t.Helper()
	h.pressKey(tcell.KeyEnter)
	h.waitFor("resources load", func() bool { return h.gui.resList.Len() > 0 })
}

// enterResources presses Enter on the resources panel and waits for full
// details (focus moves to main).
func (h *headlessGui) enterResources() {
	h.t.Helper()
	h.pressKey(tcell.KeyEnter)
	h.waitFor("resource details load", func() bool {
		res := h.selectedRes()
		return res != nil && res.Properties != nil
	})
}

// waitIdle waits until no panel is loading.
func (h *headlessGui) waitIdle() {
	h.t.Helper()
	h.waitFor("loading to finish", func() bool {
		h.gui.mu.RLock()
		defer h.gui.mu.RUnlock()
		return !h.gui.loadingSubs && !h.gui.loadingRGs && !h.gui.loadingRes && !h.gui.loadingUser
	})
}

// expectQuit asserts the main loop returned gocui.ErrQuit.
func (h *headlessGui) expectQuit() {
	h.t.Helper()
	select {
	case err := <-h.loopErr:
		if err != gocui.ErrQuit {
			h.t.Fatalf("expected ErrQuit, got %v", err)
		}
	case <-time.After(headlessTimeout):
		h.t.Fatal("app did not quit in time (possible deadlock)")
	}
}

// searchText returns the list-search input text (read on the main loop, where
// gui.searchBar is assigned).
func (h *headlessGui) searchText() string {
	h.t.Helper()
	var text string
	h.onView(func() {
		if h.gui.searchBar != nil {
			text = h.gui.searchBar.GetText()
		}
	})
	return text
}

// mainSearchText returns the main-panel highlight-search query.
func (h *headlessGui) mainSearchText() string {
	h.t.Helper()
	var text string
	h.onView(func() {
		if h.gui.mainPanelSearch != nil {
			text = h.gui.mainPanelSearch.GetSearchText()
		}
	})
	return text
}
