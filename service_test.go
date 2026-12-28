package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestUnitsForAnExistingSSHD(t *testing.T) {
	u := units("/b/nlink", "127.0.0.1:22", "", false)
	if len(u) != 1 || !strings.Contains(u[serveUnit], `ExecStart="/b/nlink" serve --to 127.0.0.1:22`) {
		t.Fatalf("%v", u)
	}
	if strings.Contains(u[serveUnit], sshdUnit) {
		t.Fatal("depends on a unit that is not installed")
	}
}

func TestUnitsWithOwnSSHD(t *testing.T) {
	u := units("/b/nlink", "127.0.0.1:2222", "/usr/sbin/sshd", false)
	if len(u) != 2 || !strings.Contains(u[serveUnit], "After="+sshdUnit) {
		t.Fatalf("%v", u)
	}
	if !strings.Contains(u[serveUnit], "RestartPreventExitStatus=78\n") {
		t.Fatal("a copied key would be retried forever")
	}
}

func TestOwnSSHDIsLocalAndKeyOnly(t *testing.T) {
	c := sshdConfig("/d", 2222)
	for _, want := range []string{"Port 2222\n", "ListenAddress 127.0.0.1\n", "AuthenticationMethods publickey\n", "PasswordAuthentication no\n", "KbdInteractiveAuthentication no\n", "DisableForwarding yes\n", `AuthorizedKeysFile "/d/authorized_keys"`} {
		if !strings.Contains(c, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func keyFingerprint(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "authorized_keys"))
	if err != nil {
		t.Fatal(err)
	}
	k, _, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		t.Fatal(err)
	}
	return ssh.FingerprintSHA256(k)
}

func TestWhatNeedsAPerson(t *testing.T) {
	password := fakeSSHD(t, func(c *ssh.ServerConfig) {
		keys(c)
		c.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, no }
	})
	if err := refusePasswordSSHD(password); !errors.Is(err, errNeedsAPerson) {
		t.Errorf("an sshd that takes passwords: %v", err)
	}
	if !errors.Is(errUnauthorized, errNeedsAPerson) {
		t.Error("a bad token")
	}
	if !errors.Is(errReplaced, errNeedsAPerson) {
		t.Error("a copied key")
	}
	if errors.Is(errNotEnrolled, errNeedsAPerson) {
		t.Error("enrolling a machine again would not bring it back")
	}
}

func TestWaitsForAnSSHDThatIsNotUpYet(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	if err := refusePasswordSSHD(addr); err == nil || errors.Is(err, errNeedsAPerson) {
		t.Fatalf("an absent sshd must be something to wait for, got %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := waitForKeyOnlySSHD(ctx, addr); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("gave up instead of waiting: %v", err)
	}
}

func TestUsersOfOneMachineStartAtTheirOwnPorts(t *testing.T) {
	for uid, want := range map[int]int{-1: 2222, 0: 2222, 1000: 2222, 1001: 2223, 1019: 2241, 1020: 2222} {
		if got := firstPort(uid); got != want {
			t.Errorf("%d: %d", uid, got)
		}
	}
}
