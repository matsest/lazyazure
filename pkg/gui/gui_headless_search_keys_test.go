package gui

// Headless tests for search control keys: space, Ctrl+U (clear),
// Ctrl+W (delete word), and backspace, in both search modes. These are
// documented keybindings; the handlers existed but nothing exercised them.

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestHeadlessSearchControlKeys(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))

	h.typeText("/")
	h.waitFor("search view", func() bool {
		_, err := h.g.View("search")
		return err == nil
	})

	// Space is inserted into the query and participates in the filter.
	h.typeText("alpha")
	h.waitFor("alpha filter", func() bool { return h.gui.subList.Len() == 1 })
	h.typeText(" ")
	h.waitFor("space appended", func() bool { return h.searchText() == "alpha " })
	if n := h.gui.subList.Len(); n != 1 {
		t.Fatalf("subList.Len after 'alpha ' = %d, want 1", n)
	}

	// Ctrl+U clears the query and the filter.
	h.pressKey(tcell.KeyCtrlU)
	h.waitFor("ctrl+u cleared text", func() bool { return h.searchText() == "" })
	h.waitFor("ctrl+u cleared filter", func() bool { return h.gui.subList.Len() == 3 })

	// Ctrl+W deletes the last word (query "mid sub" -> "mid ").
	h.typeText("mid sub")
	h.waitFor("mid sub filter", func() bool { return h.gui.subList.Len() == 1 })
	h.pressKey(tcell.KeyCtrlW)
	h.waitFor("ctrl+w deleted last word", func() bool { return h.searchText() == "mid " })
	if n := h.gui.subList.Len(); n != 1 {
		t.Fatalf("subList.Len after 'mid ' = %d, want 1", n)
	}

	// A second Ctrl+W removes the remaining word and clears the filter.
	h.pressKey(tcell.KeyCtrlW)
	h.waitFor("ctrl+w cleared remaining word", func() bool { return h.searchText() == "" })
	h.waitFor("filter cleared again", func() bool { return h.gui.subList.Len() == 3 })

	// Search still cancels normally after using the control keys.
	h.pressKey(tcell.KeyEsc)
	h.waitFor("search view closed", func() bool {
		_, err := h.g.View("search")
		return err != nil
	})
	assertPanelActive(t, h, "subscriptions")
}

func TestHeadlessMainPanelSearchControlKeys(t *testing.T) {
	h := newHeadlessGui(t, newFakeClient(3, 4, 5))
	h.enterSubscriptions()
	h.enterResourceGroups()
	h.enterResources()

	h.typeText("/")
	h.waitFor("main search view", func() bool {
		_, err := h.g.View("search")
		return err == nil
	})

	// Space participates in the highlight search.
	h.typeText("res")
	h.waitFor("res matches", func() bool { return h.gui.mainPanelSearch.GetMatchCount() > 0 })
	h.typeText(" ")
	h.waitFor("space appended in main search", func() bool { return h.mainSearchText() == "res " })

	// Ctrl+U clears the query and the highlights.
	h.pressKey(tcell.KeyCtrlU)
	h.waitFor("ctrl+u cleared main search", func() bool { return h.mainSearchText() == "" })
	h.waitFor("highlights cleared", func() bool { return h.gui.mainPanelSearch.GetMatchCount() == 0 })

	// Ctrl+W removes the last word ("res-00" -> "res-").
	h.typeText("res-00")
	h.waitFor("res-00 typed", func() bool { return h.mainSearchText() == "res-00" })
	h.pressKey(tcell.KeyCtrlW)
	h.waitFor("ctrl+w deleted word in main search", func() bool { return h.mainSearchText() == "res-" })

	// Backspace removes one character.
	h.pressKey(tcell.KeyBackspace2)
	h.waitFor("backspace removed '-'", func() bool { return h.mainSearchText() == "res" })

	// Escape from the search input cancels the whole main-panel search.
	h.pressKey(tcell.KeyEsc)
	h.waitFor("main search view closed", func() bool {
		_, err := h.g.View("search")
		return err != nil
	})
	if h.gui.mainPanelSearch.IsActive() {
		t.Fatal("main panel search still active after Escape")
	}
	assertPanelActive(t, h, "main")
}
