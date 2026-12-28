package main

// The roster as it is kept, and what a machine does with it.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// heldRoster is what is kept of a roster: all of it. The root is not from the relay: a member has it from the
// invitation, a machine from whoever added it or was the first administrator to log in with it.
type heldRoster struct {
	Root    string        `json:"root"`
	Entries []signedEntry `json:"entries"`
}

var (
	errOtherGroup   = errors.New("that is the roster of another group")
	errOtherHistory = errors.New("the relay has another history of this group than is known here")
)

func (h heldRoster) read() (*roster, error) {
	r := &roster{}
	if len(h.Entries) > 0 && hashOf(h.Entries[0].Body) != h.Root {
		return r, errOtherGroup
	}
	return r, r.follow(h.Entries)
}

// take adds what is new in entries, which may begin anywhere up to the end of what is held. What was good before a bad
// entry is kept.
func (h *heldRoster) take(entries []signedEntry) (*roster, error) {
	r, err := h.read()
	if err != nil {
		return r, err
	}
	for _, s := range entries {
		var e rosterEntry
		if json.Unmarshal([]byte(s.Body), &e) == nil && e.N >= 0 && e.N < r.N {
			if h.Entries[e.N].Body != s.Body {
				return r, errOtherHistory
			}
			continue
		}
		if r.N == 0 && hashOf(s.Body) != h.Root {
			return r, errOtherGroup
		}
		if err := r.follow([]signedEntry{s}); err != nil {
			return r, err
		}
		h.Entries = append(h.Entries, s)
	}
	return r, nil
}

func loadHeld(path string) (heldRoster, error) {
	var h heldRoster
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &h)
	}
	return h, err
}

func (h heldRoster) save(path string) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return writePrivate(path, append(b, '\n'))
}

// machineRosterPath is not rosterPath: one computer can be both, and in two groups then.
func machineRosterPath(dir string) string { return filepath.Join(dir, "machine-roster.json") }

func rosterPath() (string, error) {
	dir, err := stateDir()
	return filepath.Join(dir, "roster.json"), err
}

// takeRoster brings the machine up to date, and lets in whom the roster names. root is "" for what the relay sent.
func takeRoster(dir, id, root string, entries []signedEntry) (n int, err error) {
	var bad error
	err = changeKeys(dir, func(lines []string) ([]string, error) {
		h, err := loadHeld(machineRosterPath(dir))
		if err != nil {
			return nil, err
		}
		first := h.Root == ""
		switch {
		case first && root == "":
			return nil, errors.New("no administrator has shown this machine its group yet")
		case first:
			h.Root = root
		case root != "" && root != h.Root:
			return nil, errors.New("this machine is in another group: add it again on its network")
		}
		var r *roster
		if r, bad = h.take(entries); r.N == 0 {
			return nil, bad
		}
		if _, ours := r.Machines[id]; first && !ours {
			return nil, errors.New("that group does not have this machine")
		}
		n = r.N
		return r.keyLines(id, lines), h.save(machineRosterPath(dir))
	})
	return n, errors.Join(err, bad)
}

// startOver is for add, which may give a machine to another group: whoever can log in on its own network may. login is
// the key of whoever adds it; among the lines of the group before, it would go with them.
func startOver(dir, id, login string, h heldRoster) error {
	err := changeKeys(dir, func(lines []string) ([]string, error) {
		if err := os.Remove(machineRosterPath(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return (&roster{}).keyLines(id, lines), nil
	})
	if err == nil {
		err = allowKey(dir, login)
	}
	if err == nil && h.Root != "" {
		_, err = takeRoster(dir, id, h.Root, h.Entries)
	}
	return err
}

type rosterReply struct {
	N     int    `json:"rosterN"`
	Error string `json:"rosterError,omitempty"`
}

// rosterCommand is what an administrator's nlink runs here over ssh: see bring.
func rosterCommand(in io.Reader, out io.Writer) error {
	dir, err := linkDir()
	if err != nil {
		return err
	}
	key, err := loadKey()
	if err != nil {
		return err
	}
	var h heldRoster
	if err := json.NewDecoder(io.LimitReader(in, 64<<20)).Decode(&h); err != nil {
		return err
	}
	n, err := takeRoster(dir, machineID(key), h.Root, h.Entries)
	a := rosterReply{N: n}
	if err != nil {
		a.Error = err.Error()
	}
	return json.NewEncoder(out).Encode(a)
}

const machineGroup = "machine" // what a machine signs as, in place of an account

// groupEntries is how the relay answers all who ask for a roster. The group is "" for whoever is in none.
type groupEntries struct {
	Group   string        `json:"group"`
	Most    int           `json:"most"` // people in it, or 0 if the relay has no limit
	Entries []signedEntry `json:"entries"`
}

// fetchRoster is what a machine does when the relay says that there is more, and when it comes back.
func fetchRoster(ctx context.Context, c config, key ed25519.PrivateKey) {
	dir, err := linkDir()
	if err != nil {
		return
	}
	h, err := loadHeld(machineRosterPath(dir))
	if err != nil || h.Root == "" {
		return
	}
	c.Group, c.key = machineGroup, key
	var got groupEntries
	if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/machine-roster?from=%d", len(h.Entries)), nil, &got); err != nil {
		log.Printf("the group's roster: %v", err)
		return
	}
	if len(got.Entries) == 0 {
		return
	}
	if n, err := takeRoster(dir, machineID(key), "", got.Entries); err != nil {
		log.Printf("the group's roster: %v", err)
	} else {
		log.Printf("the group's roster has %d entries here now", n)
	}
}

// cutWhenRemoved calls cut once the key that logged in from port may not any more. sshd itself asks only at the login.
func cutWhenRemoved(ctx context.Context, dir, port string, cut func()) {
	start, seen := time.Now().Add(-2*time.Second), time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		st, err := os.Stat(machineRosterPath(dir))
		if err != nil || st.ModTime().Equal(seen) {
			continue
		}
		key := keyOnPort(dir, port, start)
		if key == "" { // not logged in yet
			continue
		}
		if keyOwner(dir, key) == key {
			log.Printf("cut the connection from port %s: its key was taken out", port)
			cut()
			return
		}
		seen = st.ModTime()
	}
}

const askRoster = `exec sh -c 'exec "$HOME/.nlink/bin/nlink" roster'`

var errOlderThere = errors.New("its nlink is older than this one: run  nlink update")

// bring takes the whole roster to one machine, for an administrator.
func (h heldRoster) bring(name string, m machine) error {
	cmd, err := sshTo(name, m, askRoster)
	if err != nil {
		return err
	}
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	var out, why bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(b), &out, &why
	runErr := cmd.Run()
	for line := range bytes.Lines(out.Bytes()) {
		var a rosterReply
		if json.Unmarshal(line, &a) != nil || a.N == 0 && a.Error == "" {
			continue
		}
		if a.Error != "" {
			return errors.New(a.Error)
		}
		return nil
	}
	if strings.Contains(why.String(), "no machine is called roster") {
		return errOlderThere
	}
	return fmt.Errorf("it could not be reached: %w", errors.New(strings.TrimSpace(why.String())+" "+fmt.Sprint(runErr)))
}

// sshLine is the key as ssh writes it, with no comment.
func sshLine(k ssh.PublicKey) string { return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) }

// samePublicKey tells whether a line of authorized_keys has this key, and no options.
func samePublicKey(line, login string) bool {
	k, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	return err == nil && len(options) == 0 && sshLine(k) == login
}

// writtenByAdd tells whether it is the line of a computer that added this machine: see saveLoginKey. The program had
// another name once, which ended the same.
func writtenByAdd(line string) bool {
	_, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	return err == nil && len(options) == 0 && strings.Contains(comment, "link@")
}
