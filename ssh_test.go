package main

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// The real ssh starts this test program again, where nlink would be started: as its ProxyCommand and to ask for
// the passphrase.
func TestMain(m *testing.M) {
	if addr := os.Getenv("TEST_SSHD"); addr != "" && len(os.Args) > 1 {
		useRememberKey(os.Getenv("TEST_REMEMBER"))
		if answerSSH(os.Args[1:]) || answerFromPage(os.Args[1:]) {
			os.Exit(0)
		}
		if os.Args[1] == "connect" {
			c, err := net.Dial("tcp", addr)
			if err != nil {
				os.Exit(1)
			}
			go io.Copy(c, os.Stdin)
			io.Copy(os.Stdout, c)
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

// sshdFor lets one key in, and answers every command with "in as USER".
func sshdFor(t *testing.T, pub string) (addr, hostKey string) {
	t.Helper()
	want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pub))
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewSignerFromKey(testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if string(k.Marshal()) != string(want.Marshal()) {
			return nil, no
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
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
			go func() {
				defer c.Close()
				conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for n := range chans {
					ch, reqs, err := n.Accept()
					if err != nil {
						return
					}
					for r := range reqs {
						r.Reply(r.Type == "exec", nil)
						if r.Type == "exec" {
							io.WriteString(ch, "in as "+conn.User())
							ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
							ch.Close()
						}
					}
				}
			}()
		}
	}()
	return l.Addr().String(), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host.PublicKey())))
}

func TestRealSSHDoesNotAskAgain(t *testing.T) {
	for _, program := range sshPrograms() {
		if _, err := exec.LookPath(program); err != nil {
			t.Logf("no %s here", program)
			continue
		}
		t.Run(program, func(t *testing.T) {
			tempHome(t)
			forget := forgetful(t)
			typing(t, "right", "right")
			pub, err := ensureLoginKey()
			if err != nil {
				t.Fatal(err)
			}
			addr, hostKey := sshdFor(t, pub)
			t.Setenv("TEST_SSHD", addr)
			m := machine{ID: strings.Repeat("a", 64), User: "admin", HostKey: hostKey}
			if err := saveMachines(map[string]machine{"box": m}); err != nil {
				t.Fatal(err)
			}
			login := func() (string, error) {
				cmd, err := sshTo("box", m, "x")
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				run := exec.CommandContext(ctx, program, cmd.Args[1:]...)
				run.Env = cmd.Env
				var errs strings.Builder
				run.Stderr = &errs
				out, err := run.Output()
				return string(out) + errs.String(), err
			}
			if out, err := login(); err != nil || !strings.Contains(out, "in as admin") {
				t.Fatalf("right after making the key: %q %v", out, err)
			}
			forget()
			n := typing(t, "right")
			for range 2 {
				if out, err := login(); err != nil || !strings.Contains(out, "in as admin") {
					t.Fatalf("after logging out: %q %v", out, err)
				}
			}
			if *n != 1 {
				t.Fatalf("%d prompts", *n)
			}
			_, m.HostKey = sshdFor(t, pub)
			if err := saveMachines(map[string]machine{"box": m}); err != nil {
				t.Fatal(err)
			}
			if out, err := login(); err == nil {
				t.Fatalf("took another host key: %q", out)
			}
		})
	}
}
