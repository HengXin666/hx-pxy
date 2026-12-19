package instance

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckStopped(t *testing.T) {
	dataDirectory := t.TempDir()
	if err := CheckStopped(dataDirectory); err != nil {
		t.Fatalf("no lock file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDirectory, "control-plane.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("CheckStopped must not create the lock file")
	}
	lock, err := Acquire(dataDirectory)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckStopped(dataDirectory); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("held lock: err = %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if err := CheckStopped(dataDirectory); err != nil {
		t.Fatalf("released lock: %v", err)
	}
	if second, err := Acquire(dataDirectory); err != nil {
		t.Fatalf("CheckStopped left a lock behind: %v", err)
	} else {
		_ = second.Close()
	}
}
