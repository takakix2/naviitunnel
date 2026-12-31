package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A login that was refused is not a machine without sh, and Windows has nothing to do with it.
func TestWhyThereIsNoBanner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the ssh here is a script")
	}
	tempHome(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	m := machine{ID: strings.Repeat("a", 64), User: "admin", HostKey: "k"}
	for _, c := range []struct {
		end, add, update string
		windows          bool
	}{
		{end: "exit 255", add: "could not log in there", update: "could not log in there\nPermission denied"},
		{end: "kill -INT $$", add: "could not log in there", update: "could not log in there\nPermission denied"},
		{end: "exit 1", add: "it has no sh", update: "there is no nlink there that could be updated", windows: true},
	} {
		script := "#!/bin/sh\necho 'Permission denied (publickey).' >&2\n" + c.end + "\n"
		if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		_, _, err := addMachine(context.Background(), config{}, "", addOptions{dest: "box", port: 22}, io.Discard, func(string) {})
		if err == nil || !strings.Contains(err.Error(), c.add) || strings.Contains(err.Error(), "Windows") != c.windows {
			t.Errorf("add, %s: %v", c.end, err)
		}
		_, err = updateMachine(context.Background(), "box", m, "")
		if err == nil || !strings.HasPrefix(err.Error(), c.update) || strings.Contains(err.Error(), "Windows") {
			t.Errorf("update, %s: %v", c.end, err)
		}
	}
}
