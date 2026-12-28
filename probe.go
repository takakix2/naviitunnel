package main

import (
	"errors"
	"fmt"
	"net"
	"os/user"
	"time"

	"golang.org/x/crypto/ssh"
)

// probing is told the port a probe comes from, before sshd can log it. serve's command notes it, so that the record
// does not take the probe for somebody refused.
var probing = func(port string) {}

// refusePasswordSSHD asks the sshd at addr whether it would take a password, without sending one: the client
// library only calls a method's callback when the server offers that method. A relay makes this sshd reachable
// from the internet, so a password login there would be a password login for the internet.
func refusePasswordSSHD(addr string) error {
	name := "nlink-probe"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	offered := ""
	stop := errors.New("probe only")
	cfg := &ssh.ClientConfig{
		User: name,
		Auth: []ssh.AuthMethod{
			ssh.PasswordCallback(func() (string, error) { offered = "password"; return "", stop }),
			ssh.KeyboardInteractive(func(string, string, []string, []bool) ([]string, error) {
				offered = "keyboard-interactive"
				return nil, stop
			}),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // nothing is sent that a wrong host could use
	}
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return fmt.Errorf("no sshd at %s: %w", addr, err)
	}
	defer conn.Close()
	if _, port, err := net.SplitHostPort(conn.LocalAddr().String()); err == nil {
		probing(port)
	}
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	c, _, _, err := ssh.NewClientConn(conn, addr, cfg)
	if err == nil {
		c.Close()
		return fmt.Errorf("%w: the sshd at %s lets a client in with no credentials at all", errNeedsAPerson, addr)
	}
	if offered != "" {
		return fmt.Errorf(`%w: the sshd at %s accepts logins by %s.
Serving it would open that login to anyone who gets past the relay.
Turn it off (PasswordAuthentication no, KbdInteractiveAuthentication no), point --to at a key-only sshd,
or pass --allow-password if you mean it`, errNeedsAPerson, addr, offered)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fmt.Errorf("the sshd at %s did not answer: %w", addr, err)
	}
	return nil
}

// errNeedsAPerson marks what will not get better by trying again. The service is not restarted on it.
var errNeedsAPerson = errors.New("cannot serve")

const exitNeedsAPerson = 78 // EX_CONFIG
