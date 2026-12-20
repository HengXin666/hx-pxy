package mihomo

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Rotation keeps the configured number of bounded backups, newest first.
func TestRotateLogBoundsFilesAndKeepsBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mihomo.log")
	now := time.Now()
	for index := 0; index < 4; index++ {
		content := bytes.Repeat([]byte{byte('a' + index)}, 100)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		rotated, err := rotateLog(path, 64, 2, now, now)
		if err != nil || !rotated {
			t.Fatalf("rotateLog() = %t, %v", rotated, err)
		}
	}
	for name, want := range map[string]byte{path + ".1": 'd', path + ".2": 'c'} {
		content, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(content, bytes.Repeat([]byte{want}, 64)) {
			t.Errorf("%s = %q, want the 64-byte tail of the %c log", filepath.Base(name), content, want)
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("unexpected third backup error = %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("active log after rotation = %v, %v; want empty", info, err)
	}
}

// Mihomo keeps writing through the descriptor it was started with; after the
// truncate its next line lands at the start of the file, not after a hole.
func TestRotateLogKeepsTheWritersDescriptor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mihomo.log")
	writer, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.Write(bytes.Repeat([]byte("x"), 128)); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if rotated, err := rotateLog(path, 64, 1, now, now); err != nil || !rotated {
		t.Fatalf("rotateLog() = %t, %v", rotated, err)
	}
	if _, err := writer.Write([]byte("after\n")); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "after\n" {
		t.Fatalf("active log = %q, want only the line written after rotation", content)
	}
}

// A small log is left alone until it is a day old; then it rotates.
func TestRotateLogRotatesAQuietLogAfterADay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mihomo.log")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if rotated, err := rotateLog(path, 1024, 2, now, now); err != nil || rotated {
		t.Fatalf("rotateLog() of a fresh small log = %t, %v; want untouched", rotated, err)
	}
	if rotated, err := rotateLog(path, 1024, 2, logStartedAt(path, now), now); err != nil || !rotated {
		t.Fatalf("rotateLog() of a two-day-old log = %t, %v; want rotated", rotated, err)
	}
	for name, want := range map[string]string{path: "", path + ".1": "old\n"} {
		data, err := os.ReadFile(name)
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", name, data, err)
		}
	}
}
