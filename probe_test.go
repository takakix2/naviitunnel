package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func fakeSSHD(t *testing.T, set func(*ssh.ServerConfig)) string {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{}
	set(cfg)
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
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
			go func() { defer c.Close(); ssh.NewServerConn(c, cfg) }()
		}
	}()
	return l.Addr().String()
}

var no = errors.New("no")

func keys(c *ssh.ServerConfig) {
	c.PublicKeyCallback = func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, no }
}

func TestKeyOnlyIsServed(t *testing.T) {
	if err := refusePasswordSSHD(fakeSSHD(t, keys)); err != nil {
		t.Fatal(err)
	}
}

func TestPasswordIsRefused(t *testing.T) {
	addr := fakeSSHD(t, func(c *ssh.ServerConfig) {
		keys(c)
		c.PasswordCallback = func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			t.Errorf("the probe sent a password")
			return nil, no
		}
	})
	if err := refusePasswordSSHD(addr); err == nil || !strings.Contains(err.Error(), "password") {
		t.Fatalf("got %v", err)
	}
}

func TestKeyboardInteractiveIsRefused(t *testing.T) {
	addr := fakeSSHD(t, func(c *ssh.ServerConfig) {
		keys(c)
		c.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			ask("", "", []string{"Password: "}, []bool{false})
			return nil, no
		}
	})
	if err := refusePasswordSSHD(addr); err == nil || !strings.Contains(err.Error(), "keyboard-interactive") {
		t.Fatalf("got %v", err)
	}
}

func TestNoAuthIsRefused(t *testing.T) {
	addr := fakeSSHD(t, func(c *ssh.ServerConfig) { c.NoClientAuth = true })
	if err := refusePasswordSSHD(addr); err == nil {
		t.Fatal("served an sshd that lets anyone in")
	}
}

func TestNothingListening(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	if err := refusePasswordSSHD(addr); err == nil {
		t.Fatal("served a closed port")
	}
}
