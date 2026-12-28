package main

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

const asItWas = "func (s *hybridSlowStart) ShouldExitSlowStart("

// quicChanged changes one thing in quic-go for the programs that are handed out, and returns the go.mod to build them
// with. quic-go stops speeding up as soon as the answers take a few milliseconds longer, which on a mobile line they
// always do: 5 to 25 Mbps became 67 to 75. Without the change all works, only slower.
func quicChanged() (string, error) {
	const module, mod = "github.com/quic-go/quic-go", "dist/go.mod"
	b, err := exec.Command("go", "mod", "download").CombinedOutput()
	if err != nil {
		return "", errors.New(string(b))
	}
	b, err = exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module).Output()
	if err != nil {
		return "", err
	}
	dir := filepath.Join("dist", "quic-go")
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.CopyFS(dir, os.DirFS(strings.TrimSpace(string(b)))); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "internal", "congestion", "hybrid_slow_start.go")
	b, err = os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if strings.Count(string(b), asItWas) != 1 {
		return "", errors.New("quic-go has changed: look again at its slow start, and at this file")
	}
	text := strings.Replace(string(b), asItWas, asItWas+`time.Duration, time.Duration, protocol.ByteCount) bool {
	return false
}

func (s *hybridSlowStart) asItWas(`, 1)
	if err := os.Remove(path); err != nil { // the copy is read-only, as the original
		return "", err
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return "", err
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		b, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join("dist", name), b, 0o644); err != nil {
			return "", err
		}
	}
	return mod, exec.Command("go", "mod", "edit", "-replace", module+"=./dist/quic-go", mod).Run()
}

var modfile = sync.OnceValue(func() string {
	path, err := quicChanged()
	if err != nil {
		log.Fatal("changing quic-go: ", err)
	}
	return path
})
