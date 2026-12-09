package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInputCaptureTransportBoundary(t *testing.T) {
	for _, item := range []struct {
		name, raw string
		accept    bool
	}{
		{"compact", "{}", true},
		{"single LF", "{}\n", true},
		{"empty", "", false},
		{"only LF", "\n", false},
		{"repeat LF", "{}\n\n", false},
		{"CRLF", "{}\r\n", false},
		{"bare CR", "{}\r", false},
	} {
		t.Run(item.name, func(t *testing.T) {
			path := inputFixture(t, []byte(item.raw))
			raw, err := readCapture(path)
			if item.accept {
				if err != nil || string(raw) != "{}" {
					t.Fatalf("readCapture = %q, %v; want compact bytes", raw, err)
				}
			} else if err == nil {
				t.Fatalf("readCapture unexpectedly accepted %q", raw)
			}
		})
	}
}

func TestInputSourcePreservesBytesAndBounds(t *testing.T) {
	raw := bytes.Repeat([]byte{' '}, sourceByteLimit)
	copy(raw, "\t{}")
	copy(raw[len(raw)-3:], "\r\n\n")
	got, err := readSource(inputFixture(t, raw))
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("exact-limit source bytes changed or were rejected: %v", err)
	}
	for _, fixture := range [][]byte{nil, append(raw, ' ')} {
		if _, err := readSource(inputFixture(t, fixture)); err == nil {
			t.Fatalf("unexpectedly accepted source of %d bytes", len(fixture))
		}
	}
}

func TestInputRejectsCaptureLargerThanWireLimitAndLF(t *testing.T) {
	path := inputFixture(t, nil)
	if err := os.Truncate(path, captureByteLimit+2); err != nil {
		t.Fatal(err)
	}
	if _, err := readCapture(path); err == nil {
		t.Fatal("accepted capture larger than canonical envelope plus transport LF")
	}
}

func TestInputRejectsNonregularPath(t *testing.T) {
	root := t.TempDir()
	if _, err := readSource(root); err == nil {
		t.Fatal("accepted a directory as source")
	}
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(inputFixture(t, []byte("{}")), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := readCapture(link); err == nil {
		t.Fatal("accepted a symlink as capture")
	}
}

func inputFixture(t *testing.T, raw []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
