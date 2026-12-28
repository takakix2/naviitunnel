//go:build !windows

package main

import (
	"bytes"
	"net"
	"os"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

func withAgent(fn func(agent.ExtendedAgent) error) error {
	conn, err := net.Dial("unix", os.Getenv("SSH_AUTH_SOCK"))
	if err != nil {
		return err
	}
	defer conn.Close()
	return fn(agent.NewClient(conn))
}

func canRemember() bool {
	return withAgent(func(a agent.ExtendedAgent) error { _, err := a.List(); return err }) == nil
}

func remember(key any, _ string) error {
	return withAgent(func(a agent.ExtendedAgent) error {
		return a.Add(agent.AddedKey{PrivateKey: key, Comment: "nlink"})
	})
}

// remembered tells whether the agent holds the key at path.
func remembered(path string, _ func(string) (any, bool)) bool {
	b, err := os.ReadFile(path + ".pub")
	if err != nil {
		return false
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return false
	}
	found := false
	withAgent(func(a agent.ExtendedAgent) error {
		keys, err := a.List()
		for _, k := range keys {
			found = found || bytes.Equal(k.Blob, pub.Marshal())
		}
		return err
	})
	return found
}

func askpassEnv() []string { return nil }

func answerSSH([]string) bool { return false }
