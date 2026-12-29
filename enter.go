package main

// Logging in to a machine with the ssh program.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// sshEnv is added to the environment of every ssh.  nlink config  has it ask there and not at the terminal.
var sshEnv []string

func loginKeyPath() (string, error) {
	dir, err := stateDir()
	return filepath.Join(dir, "id"), err
}

// ensureLoginKey returns this computer's public key for machines, making it the first time.
func ensureLoginKey() (string, error) {
	path, err := loginKeyPath()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := makeLoginKey(path); err != nil {
			return "", err
		}
	}
	b, err := os.ReadFile(path + ".pub")
	return strings.TrimSpace(string(b)), err
}

// sshTo builds the ssh command for a machine. Its host key is the one learned by add, and nothing else is accepted:
// there is no "first time" to ask about.
func sshTo(name string, m machine, args ...string) (*exec.Cmd, error) {
	return sshAsking(60, name, m, args...)
}

// sshAsking is sshTo with the seconds of silence after which ssh asks whether the machine is still there. The third
// question without an answer ends the connection. It cannot be among args: ssh takes the first of two values.
func sshAsking(every int, name string, m machine, args ...string) (*exec.Cmd, error) {
	if m.HostKey == "" || m.User == "" {
		return nil, fmt.Errorf("%s was enrolled by hand; add it from its own network first:  nlink add [USER@]ADDRESS --name %s", name, name)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	key, err := loginKeyPath()
	if err != nil {
		return nil, err
	}
	if m.Guest != nil {
		if key, err = guestKeyPath(name); err != nil {
			return nil, err
		}
	}
	known, err := knownHostsPath()
	if err != nil {
		return nil, err
	}
	o := []string{
		"-o", "ProxyCommand=\"" + percent(self) + "\" connect " + name,
		"-o", "HostKeyAlias=" + m.ID,
		"-o", "UserKnownHostsFile=" + sshPath(known),
		"-o", "StrictHostKeyChecking=yes",
		"-o", "UpdateHostKeys=no",
		"-o", "IdentityFile=" + sshPath(key),
		"-o", "IdentitiesOnly=yes",
		"-o", "PreferredAuthentications=publickey",
		"-o", fmt.Sprintf("ServerAliveInterval=%d", every),
		"-l", readUser(m.User),
		name, // no "--" before it, so that args can begin with options for ssh, as in  ssh NAME -t COMMAND
	}
	cmd := exec.Command("ssh", append(o, args...)...)
	cmd.Env = append(os.Environ(), sshEnv...)
	if m.Guest == nil {
		cmd.Env = append(cmd.Env, unlock()...)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd, nil
}

// sshPath writes a path the way ssh options take it. It is quoted only if it must be: Git's ssh on Windows misreads
// a quote in an argument that has no space.
func sshPath(p string) string {
	if strings.ContainsAny(p, " \t") {
		return `"` + percent(p) + `"`
	}
	return percent(p)
}

func percent(p string) string { return strings.ReplaceAll(filepath.ToSlash(p), "%", "%%") }

func enter(ctx context.Context, name string, args []string) error {
	all, err := loadMachines()
	if err != nil {
		return err
	}
	m, ok := all[name]
	if !ok { // somebody else may have added it to the group just now
		if c, err := loggedIn(); err == nil {
			if _, err := openGroup(ctx, c); err == nil {
				if all, err = loadMachines(); err != nil {
					return err
				}
				m, ok = all[name]
			}
		}
	}
	if !ok {
		return fmt.Errorf("no machine is called %s. See  nlink list  and  nlink help", name)
	}
	if len(args) > 0 && args[0] == "--keep" {
		return enterKept(ctx, name, m, args[1:])
	}
	if m.Guest != nil {
		if handled, err := enterAsGuest(ctx, name, m, args); handled {
			return err
		}
	}
	cmd, err := sshTo(name, m, args...)
	if err != nil {
		return err
	}
	if len(args) == 0 { // many machines can have the same host name in their prompt
		fmt.Fprintf(stderr, "── %s ──\n", name)
	}
	return cmd.Run()
}

func waitUntilReachable(ctx context.Context, c config, name, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		ws, err := c.dialMachine(ctx, name, id)
		if err == nil {
			ws.CloseNow()
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
}
