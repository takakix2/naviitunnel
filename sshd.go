package main

// The sshd that only the relay leads to: this program's own, on 127.0.0.1 and for keys only.

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

func sshdConfig(dir string, port int) string {
	return fmt.Sprintf(`# Written by nlink. Only the keys in authorized_keys next to this file can log in.
Port %d
ListenAddress 127.0.0.1
HostKey "%[2]s/hostkey"
PidFile "%[2]s/sshd.pid"
AuthorizedKeysFile "%[2]s/authorized_keys"
AuthenticationMethods publickey
PubkeyAuthentication yes
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
DisableForwarding yes
Subsystem sftp internal-sftp
`, port, dir)
}

func findSSHD() (string, error) {
	if p, err := exec.LookPath("sshd"); err == nil {
		return p, nil
	}
	const usual = "/usr/sbin/sshd"
	if _, err := os.Stat(usual); err != nil {
		return "", errors.New("sshd is not installed on this machine")
	}
	return usual, nil
}

// ensureHostKey returns the public host key of our own sshd, making the key the first time.
func ensureHostKey(dir string) (string, error) {
	path := filepath.Join(dir, "hostkey")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", path).CombinedOutput(); err != nil {
			return "", fmt.Errorf("ssh-keygen: %s", out)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	// From the private key, which is what sshd will use; the .pub beside it could be another.
	k, err := ssh.ParsePrivateKey(b)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k.PublicKey()))), nil
}

var portLine = regexp.MustCompile(`(?m)^Port (\d+)$`)

// ownPort is the port our own sshd was installed with, or 0.
func ownPort(dir string) int {
	b, _ := os.ReadFile(filepath.Join(dir, "sshd_config"))
	if m := portLine.FindSubmatch(b); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		return n
	}
	return 0
}

func portIsFree(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

func ownSSHDRuns() bool { return systemctl("is-active", "--quiet", sshdUnit) == nil }

// pickPort keeps the port of an earlier install while its sshd is running, and finds a free one otherwise.
func pickPort(dir string) (int, error) {
	if p := ownPort(dir); p != 0 && (ownSSHDRuns() || portIsFree(p)) {
		return p, nil
	}
	for i := range 20 {
		if p := firstPort(os.Getuid()) + i; portIsFree(p) {
			return p, nil
		}
	}
	return 0, errors.New("ports 2222 to 2260 are all taken on this machine")
}

// firstPort differs between the users of a machine. Another's sshd may only be closed now: its port looks free.
func firstPort(uid int) int { return 2222 + max(uid-1000, 0)%20 }

// startOwnSSHD writes the sshd's config and starts it, with serve in front.
func startOwnSSHD(home, sshd string, port int) error {
	dir := dirIn(home)
	if err := writePrivate(filepath.Join(dir, "sshd_config"), []byte(sshdConfig(dir, port))); err != nil {
		return err
	}
	return startService(home, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), sshd)
}

func installOwnSSHD(home, dir string, port int, keyFile string) error {
	sshd, err := findSSHD()
	if err != nil {
		return err
	}
	if port == 0 {
		if port, err = pickPort(dir); err != nil {
			return err
		}
	} else if !portIsFree(port) && (port != ownPort(dir) || !ownSSHDRuns()) {
		return fmt.Errorf("port %d is taken on this machine; pick another with --port", port)
	}
	keys := filepath.Join(dir, "authorized_keys")
	if keyFile != "" {
		b, err := os.ReadFile(keyFile)
		if err != nil {
			return err
		}
		if _, _, _, _, err := ssh.ParseAuthorizedKey(b); err != nil {
			return fmt.Errorf("%s is not an ssh public key", keyFile)
		}
		if err := writePrivate(keys, b); err != nil {
			return err
		}
	} else if _, err := os.Stat(keys); err != nil {
		return errors.New("--own-sshd needs --key <file>: the public key that may log in")
	}
	if _, err := ensureHostKey(dir); err != nil {
		return err
	}
	return startOwnSSHD(home, sshd, port)
}

// runSSHD runs our sshd and records who logs in. sshd is told to write its log to stderr.
func runSSHD(args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	dir, err := linkDir()
	if err != nil {
		return err
	}
	argv := []string{"-D", "-e", "-f", filepath.Join(dir, "sshd_config")}
	// Without PAM nobody else tells a login where the user's systemd is. What it starts to outlive it, such as berthd,
	// needs that to leave this service; it would be stopped with it otherwise.
	if r := os.Getenv("XDG_RUNTIME_DIR"); r != "" {
		argv = append(argv, "-o", "SetEnv=XDG_RUNTIME_DIR="+r)
	}
	cmd := exec.Command(args[0], argv...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = &loginWatcher{dir: dir, out: os.Stderr}
	return cmd.Run()
}
