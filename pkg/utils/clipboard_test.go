package utils

import (
	"errors"
	"testing"
)

func TestCopyToClipboardDelegatesText(t *testing.T) {
	var got []string
	restore := SetClipboardWriterForTesting(func(text string) error {
		got = append(got, text)
		return nil
	})
	defer restore()

	if err := CopyToClipboard("first"); err != nil {
		t.Fatalf("CopyToClipboard: %v", err)
	}
	if err := CopyToClipboard("second"); err != nil {
		t.Fatalf("CopyToClipboard: %v", err)
	}

	if len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Fatalf("clipboard writes = %v, want [first second]", got)
	}
}

func TestCopyToClipboardPropagatesError(t *testing.T) {
	wantErr := errors.New("clipboard unavailable")
	restore := SetClipboardWriterForTesting(func(string) error { return wantErr })
	defer restore()

	if err := CopyToClipboard("x"); !errors.Is(err, wantErr) {
		t.Fatalf("CopyToClipboard error = %v, want %v", err, wantErr)
	}
}

func TestClipboardWriterHookRestores(t *testing.T) {
	var calls []string
	restoreOuter := SetClipboardWriterForTesting(func(text string) error {
		calls = append(calls, "outer:"+text)
		return nil
	})
	defer restoreOuter()

	restoreInner := SetClipboardWriterForTesting(func(text string) error {
		calls = append(calls, "inner:"+text)
		return nil
	})

	_ = CopyToClipboard("a")
	restoreInner()
	_ = CopyToClipboard("b")

	if len(calls) != 2 || calls[0] != "inner:a" || calls[1] != "outer:b" {
		t.Fatalf("clipboard calls = %v, want [inner:a outer:b]", calls)
	}
}
