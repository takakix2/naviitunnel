package main

// Which relay this computer uses and as whom, and where that is kept.

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// config is config.json, on a machine as well as where the owner sits.
type config struct {
	Relay string `json:"relay"`
	Token string `json:"token,omitempty"` // the owner's; a machine that only serves has none
	// After a login, in place of the token: the owner's group. This computer then signs with pc.key.
	Group string             `json:"group,omitempty"`
	key   ed25519.PrivateKey // pc.key, if it is at hand
}

// configEnv names another config file. What else is kept lies beside that file.
const configEnv = "NLINK_CONFIG"

func configPath() (string, error) {
	if p := os.Getenv(configEnv); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(dirIn(home), "config.json"), err
}

func checkRelayURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not a URL", raw)
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", errors.New("the relay URL must start with https:// (the token is sent to it)")
	}
	relay := strings.TrimRight(u.String(), "/")
	if relay == oldHostedRelay {
		relay = hostedRelay
	}
	return relay, nil
}

func saveConfig(path string, c config) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	return writePrivate(path, append(b, '\n'))
}

var errNotSetUp = errors.New("no relay is set up yet: run  nlink setup <relay-url>")

func loadConfig() (config, error) {
	var c config
	path, err := configPath()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, errNotSetUp
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c.Relay, err = checkRelayURL(c.Relay)
	return c, err
}

func setup(args []string) error {
	fs := newFlags("setup")
	forMachine := fs.Bool("machine", false, "this is a machine to reach: make its key, ask for no token")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New(usage)
	}
	relay, err := checkRelayURL(fs.Arg(0))
	if err != nil {
		return err
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	if *forMachine {
		key, err := setupMachine(relay)
		if err != nil {
			return err
		}
		fmt.Println(machineID(key))
		return nil
	}
	return setupOwner(path, relay)
}

// setupOwner saves a relay of one's own and its token, which it reads from stdin.
func setupOwner(path, relay string) error {
	c := config{Relay: relay}
	fmt.Fprint(stderr, "token: ")
	b, err := io.ReadAll(io.LimitReader(lineReader{os.Stdin}, 4096))
	if err != nil {
		return err
	}
	c.Token = strings.TrimSpace(string(b))
	if len(c.Token) < 32 {
		return errors.New("the token must be at least 32 characters")
	}
	if err := saveConfig(path, c); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "\nsaved to %s\n", path)
	return nil
}

// setupMachine makes this machine one that waits at the relay. It does not move a machine from one relay to another:
// that relay may be another owner's, and the token kept for it would be lost.
func setupMachine(relay string) (ed25519.PrivateKey, error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}
	c, err := loadConfig()
	switch {
	case errors.Is(err, errNotSetUp):
		c = config{}
	case err != nil:
		return nil, err
	case c.Relay != relay:
		return nil, fmt.Errorf("this machine already uses the relay %s; to change that, remove %s there first", c.Relay, path)
	}
	c.Relay = relay
	key, err := ensureKey()
	if err != nil {
		return nil, err
	}
	return key, saveConfig(path, c)
}

func loadOwnerConfig() (config, error) {
	c, err := loadConfig()
	if errors.Is(err, errNotSetUp) || err == nil && c.Token == "" && c.Group == "" {
		err = errors.New("you are not logged in: run  nlink login  (with a relay of your own:  nlink setup <relay-url>)")
	}
	return c, err
}

// lineReader ends at the first newline, so a token typed at a terminal needs only Enter.
type lineReader struct{ r io.Reader }

func (l lineReader) Read(p []byte) (int, error) {
	var b [1]byte
	n, err := l.r.Read(b[:])
	if n == 0 {
		return 0, err
	}
	if b[0] == '\n' {
		return 0, io.EOF
	}
	p[0] = b[0]
	return 1, nil
}

// stateDir holds the config, the machine's key and the caller's list of machines.
func stateDir() (string, error) {
	p, err := configPath()
	return filepath.Dir(p), err
}

// writePrivate replaces path in one step, readable only by this user.
func writePrivate(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".link-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func linkDir() (string, error) {
	home, err := os.UserHomeDir()
	return dirIn(home), err
}

// dirIn is where everything of ours is kept.
func dirIn(home string) string { return filepath.Join(home, ".nlink") }
