package utils

import (
	"github.com/atotto/clipboard"
)

// writeClipboard writes to the system clipboard. Package-level so tests can
// substitute it: a test must not modify the developer's clipboard.
var writeClipboard = clipboard.WriteAll

// CopyToClipboard copies text to the system clipboard
func CopyToClipboard(text string) error {
	return writeClipboard(text)
}

// SetClipboardWriterForTesting replaces the clipboard writer with fn and
// returns a function that restores the previous writer. Tests that exercise a
// clipboard-writing code path MUST install a stub through this so they do not
// overwrite the real clipboard. It is only for tests.
func SetClipboardWriterForTesting(fn func(string) error) (restore func()) {
	prev := writeClipboard
	writeClipboard = fn
	return func() { writeClipboard = prev }
}

// IsClipboardAvailable checks if the clipboard is available on the system
func IsClipboardAvailable() bool {
	// The atotto/clipboard library handles this internally for each platform
	// Just try to read from clipboard to check if it's working
	_, err := clipboard.ReadAll()
	return err == nil
}
