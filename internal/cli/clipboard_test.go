package cli

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestWriteOSC52(t *testing.T) {
	var buf bytes.Buffer
	const sample = "http://localhost:8080/callback"
	if err := writeOSC52(sample, &buf); err != nil {
		t.Fatalf("writeOSC52() error = %v", err)
	}
	want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(sample)) + "\x07"
	if buf.String() != want {
		t.Fatalf("OSC52 output = %q, want %q", buf.String(), want)
	}
}

func TestCopyToClipboardOSC52Fallback(t *testing.T) {
	var buf bytes.Buffer
	if method, ok := copyWithSystemTool("plan9", "hello"); ok || method != "" {
		t.Fatalf("expected no system tool on unsupported OS, got %q %v", method, ok)
	}
	if err := writeOSC52("hello", &buf); err != nil {
		t.Fatalf("writeOSC52() error = %v", err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty OSC 52 sequence")
	}
}
