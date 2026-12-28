package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

// The passphrase of this computer's login key is asked for once, then remembered until the user logs out:
// by the ssh agent where there is one, and in remember_windows.go on Windows, whose agent is off by default and
// takes an administrator to turn on.

// ask reads a passphrase at the terminal. Tests replace it.
var ask = func(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errNoTerminal
	}
	fmt.Fprint(stderr, prompt)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(stderr)
	return string(b), err
}

var errNoTerminal = errors.New("a passphrase can only be typed at a terminal")

// makeLoginKey creates the key at path, and path.pub, with a passphrase chosen at the terminal.
func makeLoginKey(path string) error {
	fmt.Fprintln(stderr, "Creating an SSH key for this computer.\n"+
		"Choose a passphrase to protect it. You'll enter it once each time you sign in to this computer.\n"+
		"Leave it empty for none, but then anyone who gets this computer can reach all your machines.")
	fmt.Fprintln(stderr)
	var pass string
	for {
		var err error
		if pass, err = ask("Passphrase: "); err != nil {
			return err
		}
		if pass == "" {
			break
		}
		again, err := ask("Confirm passphrase: ")
		if err != nil {
			return err
		}
		if again == pass {
			break
		}
		fmt.Fprintln(stderr, "Passphrases don't match. Try again.")
	}
	return saveLoginKey(path, pass)
}

// saveLoginKey creates the key at path, and path.pub. An empty passphrase is none.
func saveLoginKey(path, pass string) error {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	comment := "nlink@" + host
	var block *pem.Block
	if pass == "" {
		block, err = ssh.MarshalPrivateKey(key, comment)
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, comment, []byte(pass))
	}
	if err != nil {
		return err
	}
	pub, err := ssh.NewPublicKey(key.Public())
	if err != nil {
		return err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " " + comment + "\n"
	if err := writePrivate(path+".pub", []byte(line)); err != nil {
		return err
	}
	if err := writePrivate(path, pem.EncodeToMemory(block)); err != nil {
		return err
	}
	if pass != "" {
		remember(key, pass) // if that fails, it is only asked for again
	}
	return nil
}

// lockedKey returns where this computer's login key is and what tries a passphrase on it, if it has one.
func lockedKey() (path string, opens func(pass string) (any, bool), locked bool) {
	path, err := loginKeyPath()
	if err != nil {
		return "", nil, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, false
	}
	_, err = ssh.ParseRawPrivateKey(b)
	var missing *ssh.PassphraseMissingError
	return path, func(pass string) (any, bool) {
		key, err := ssh.ParseRawPrivateKeyWithPassphrase(b, []byte(pass))
		return key, err == nil
	}, errors.As(err, &missing)
}

// asksEachTime tells whether every ssh will ask for the passphrase by itself.
func asksEachTime() bool {
	path, opens, locked := lockedKey()
	return locked && !remembered(path, opens)
}

// unlock sees to it that ssh will not have to ask for the passphrase, and returns what to add to ssh's environment.
// Where it cannot, ssh asks by itself.
func unlock() []string {
	path, opens, locked := lockedKey()
	if !locked {
		return nil
	}
	if remembered(path, opens) {
		return askpassEnv()
	}
	if !canRemember() {
		return nil
	}
	for range 3 {
		pass, err := ask("Passphrase: ")
		if err != nil {
			return nil
		}
		if key, ok := opens(pass); ok {
			if remember(key, pass) != nil {
				return nil
			}
			return askpassEnv()
		}
		fmt.Fprintln(stderr, "Wrong passphrase. Try again.")
	}
	return nil
}
