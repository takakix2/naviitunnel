//go:build !windows

package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh/agent"
)

// forgetful gives the test its own agent. The function it returns is logging out.
func forgetful(t *testing.T) func() {
	t.Helper()
	dir, err := os.MkdirTemp("", "al") // t.TempDir is too long for a socket on macOS
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ring := agent.NewKeyring()
	l, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(ring, c)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", l.Addr().String())
	return func() { ring.RemoveAll() }
}

func useRememberKey(string) {}

func sshPrograms() []string { return []string{"ssh"} }
