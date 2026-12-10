package utils

import (
	"github.com/pkg/browser"
)

// openURL launches the system browser. It is a package-level variable so tests
// can substitute it: calling the real launcher from a test opens actual browser
// tabs on the developer's machine (and CI has no browser).
var openURL = browser.OpenURL

// OpenBrowser opens the given URL in the system's default browser
// This is cross-platform and works on Linux (xdg-open), macOS (open), and Windows (start)
func OpenBrowser(url string) error {
	return openURL(url)
}

// SetBrowserLauncherForTesting replaces the browser launcher with fn and returns
// a function that restores the previous launcher. Tests that exercise a
// browser-opening code path MUST install a stub through this; otherwise real
// browser windows open when the tests run. It is only for tests.
func SetBrowserLauncherForTesting(fn func(string) error) (restore func()) {
	prev := openURL
	openURL = fn
	return func() { openURL = prev }
}
