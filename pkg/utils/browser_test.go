package utils

import (
	"errors"
	"testing"
)

// stubOpenURL replaces the browser launcher for the duration of a test.
// Tests must never invoke the real launcher: it would open browser windows.
func stubOpenURL(t *testing.T, fn func(string) error) {
	t.Helper()
	orig := openURL
	openURL = fn
	t.Cleanup(func() { openURL = orig })
}

func TestOpenBrowserDelegatesURL(t *testing.T) {
	urls := []string{
		"https://portal.azure.com",
		"http://example.com",
		"https://portal.azure.com/#@tenant/resource/subscriptions/123/overview",
	}

	var got []string
	stubOpenURL(t, func(url string) error {
		got = append(got, url)
		return nil
	})

	for _, url := range urls {
		if err := OpenBrowser(url); err != nil {
			t.Fatalf("OpenBrowser(%q) returned error: %v", url, err)
		}
	}

	if len(got) != len(urls) {
		t.Fatalf("launcher called %d times, want %d", len(got), len(urls))
	}
	for i, url := range urls {
		if got[i] != url {
			t.Errorf("launcher arg %d = %q, want %q (URL must be passed through unchanged)", i, got[i], url)
		}
	}
}

func TestOpenBrowserPropagatesError(t *testing.T) {
	wantErr := errors.New("no browser available")
	stubOpenURL(t, func(string) error { return wantErr })

	if err := OpenBrowser("https://example.com"); !errors.Is(err, wantErr) {
		t.Fatalf("OpenBrowser error = %v, want %v", err, wantErr)
	}
}
