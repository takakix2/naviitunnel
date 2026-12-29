package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUndoWaits(t *testing.T) {
	t.Setenv("USERPROFILE", t.TempDir())
	dir, err := linkDir()
	if err != nil {
		t.Fatal(err)
	}
	now := programPath(dir)
	if err := os.MkdirAll(filepath.Dir(now), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(now+".prev", []byte("older"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := services.undoLater(now+".prev", now, serveUnit); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(now + ".prev"); !os.IsNotExist(err) {
		t.Error("the one from the update before is still there")
	}
	if err := services.undoLater(now+".prev", now, serveUnit); err == nil {
		t.Error("two updates at once")
	}
	if err := services.keep(); err != nil {
		t.Fatal(err)
	}
	if _, waits := loadUndoing(dir); waits {
		t.Error("it would still be undone")
	}
	if err := services.keep(); err == nil {
		t.Error("kept twice: whoever is late must hear that it was undone")
	}
}
