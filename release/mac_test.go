package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamesSigner(t *testing.T) {
	words := func(ws ...uint32) (b []byte) {
		for _, w := range ws {
			b = binary.BigEndian.AppendUint32(b, w)
		}
		return b
	}
	for name, c := range map[string]struct {
		signature []byte
		want      bool
	}{
		"a certificate": {words(0xfade0cc0, 40, 2, 0, 28, 0x10000, 28, 0xfade0b01, 12, 1), true},
		"an empty one":  {words(0xfade0cc0, 28, 1, 0x10000, 20, 0xfade0b01, 8), false},
		"none":          {words(0xfade0cc0, 20, 1, 0, 20), false},
		"nonsense":      {words(0xfade0cc0, 20, 1, 0x10000, 0xffffffff), false},
		"nothing":       {nil, false},
	} {
		if got := namesSigner(c.signature); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestCheckMac(t *testing.T) {
	// A small program in a repository of its own, so that this does not depend on what is committed here.
	dir := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module x\ngo 1.26\n", "main.go": "package main\nfunc main() {}\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	do := func(name string, args ...string) string {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=-buildvcs=true")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	do("git", "init", "-q")
	do("git", "add", ".")
	do("git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x")
	commit := do("git", "rev-parse", "HEAD")
	path := filepath.Join(t.TempDir(), "x")
	do("go", "build", "-o", path, ".")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ arch, commit, want string }{
		{"amd64", commit, "it is for darwin/arm64"},
		{"arm64", strings.Repeat("0", 40), "not from this commit"},
		{"arm64", commit, "not signed"},
	} {
		if err := checkMac(b, c.arch, c.commit); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v, not %q", err, c.want)
		}
	}
}
