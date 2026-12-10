package gui

// Headless tests for the portal actions ('o' opens the browser, 'c' copies the
// URL). Both are stubbed via utils test hooks: without them these tests would
// open real browser tabs and overwrite the clipboard.

import (
	"errors"
	"strings"
	"testing"

	"github.com/matsest/lazyazure/pkg/utils"
)

func TestHeadlessOpenPortalAction(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	var opened []string
	var openErr error
	restore := utils.SetBrowserLauncherForTesting(func(url string) error {
		opened = append(opened, url)
		return openErr
	})
	defer restore()

	// Subscriptions panel: first subscription is selected by default.
	h.typeText("o")
	h.waitFor("subscription URL opened", func() bool { return len(opened) == 1 })
	wantSub := utils.BuildSubscriptionPortalURL("tenant-1", "/subscriptions/sub-00")
	if opened[0] != wantSub {
		t.Errorf("opened %q, want %q", opened[0], wantSub)
	}
	h.waitFor("subscription status", func() bool {
		return strings.Contains(strings.Join(h.viewLines("status"), "\n"), "Opening subscription portal link")
	})

	// Resource Groups panel.
	h.enterSubscriptions()
	h.typeText("o")
	h.waitFor("RG URL opened", func() bool { return len(opened) == 2 })
	wantRG := utils.BuildResourceGroupPortalURL("tenant-1", "/subscriptions/sub-00", "rg-00")
	if opened[1] != wantRG {
		t.Errorf("opened %q, want %q", opened[1], wantRG)
	}

	// Resources panel.
	h.enterResourceGroups()
	h.typeText("o")
	h.waitFor("resource URL opened", func() bool { return len(opened) == 3 })
	wantRes := utils.BuildResourcePortalURL("tenant-1",
		"/subscriptions/sub-00/resourceGroups/rg-00/providers/Microsoft.Storage/storageAccounts/res-00")
	if opened[2] != wantRes {
		t.Errorf("opened %q, want %q", opened[2], wantRes)
	}

	// Failure branch: the user sees an error message instead of a crash.
	openErr = errors.New("no browser")
	h.typeText("o")
	h.waitFor("failure status", func() bool {
		return strings.Contains(strings.Join(h.viewLines("status"), "\n"), "Failed to open browser")
	})
}

func TestHeadlessCopyPortalAction(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	var copied []string
	var copyErr error
	restore := utils.SetClipboardWriterForTesting(func(text string) error {
		copied = append(copied, text)
		return copyErr
	})
	defer restore()

	h.typeText("c")
	h.waitFor("subscription URL copied", func() bool { return len(copied) == 1 })
	wantSub := utils.BuildSubscriptionPortalURL("tenant-1", "/subscriptions/sub-00")
	if copied[0] != wantSub {
		t.Errorf("copied %q, want %q", copied[0], wantSub)
	}
	h.waitFor("copy status", func() bool {
		return strings.Contains(strings.Join(h.viewLines("status"), "\n"), "Copied subscription portal link")
	})

	// Move to a resource group and copy again.
	h.enterSubscriptions()
	h.typeText("c")
	h.waitFor("RG URL copied", func() bool { return len(copied) == 2 })
	wantRG := utils.BuildResourceGroupPortalURL("tenant-1", "/subscriptions/sub-00", "rg-00")
	if copied[1] != wantRG {
		t.Errorf("copied %q, want %q", copied[1], wantRG)
	}

	// Failure branch.
	copyErr = errors.New("clipboard unavailable")
	h.typeText("c")
	h.waitFor("copy failure status", func() bool {
		return strings.Contains(strings.Join(h.viewLines("status"), "\n"), "Failed to copy")
	})
}

func TestHeadlessPortalActionWithNoSelection(t *testing.T) {
	// Empty data: pressing 'o'/'c' must show a message, not panic or launch.
	client := newFakeClient(0, 0, 0)
	h := newHeadlessGuiRaw(t, client)
	// With no data there is no "loaded" state to wait on; wait for the startup
	// loads to settle so their final status refresh cannot overwrite ours.
	h.waitFor("startup loads settled", func() bool {
		h.gui.mu.RLock()
		defer h.gui.mu.RUnlock()
		return !h.gui.loadingSubs && !h.gui.loadingUser && h.gui.currentUser != nil
	})

	var opened, copied int
	restoreB := utils.SetBrowserLauncherForTesting(func(string) error { opened++; return nil })
	defer restoreB()
	restoreC := utils.SetClipboardWriterForTesting(func(string) error { copied++; return nil })
	defer restoreC()

	h.typeText("o")
	h.waitFor("no-selection status", func() bool {
		return strings.Contains(strings.Join(h.viewLines("status"), "\n"), "No subscription selected")
	})
	// Regression: a background status refresh (e.g. a late loading update)
	// must not wipe the message.
	h.onView(func() { h.gui.updateStatus() })
	if got := strings.Join(h.viewLines("status"), "\n"); !strings.Contains(got, "No subscription selected") {
		t.Fatalf("temporary status lost after a status refresh: %q", got)
	}
	h.typeText("c")
	h.waitFor("no-selection copy status", func() bool {
		line := strings.Join(h.viewLines("status"), "\n")
		return strings.Contains(line, "No subscription selected")
	})

	if opened != 0 || copied != 0 {
		t.Fatalf("launchers called with no selection: opened=%d copied=%d", opened, copied)
	}
	h.sendQuit()
	h.expectQuit()
}
