package main

// The roster says who is in a group, with which keys, and what its machines are. It is a list of changes, each signed
// and each naming the one before. The relay keeps it and hands it out, and can add nothing to it. relay/roster.ts takes
// and refuses the same entries as this file: one that the relay took and a machine refuses would block all after it.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// rosterEntry is one change. Which fields each kind has is in entryFields.
type rosterEntry struct {
	N       int     `json:"n"`    // from 0
	Prev    string  `json:"prev"` // the hash of the one before
	Time    int64   `json:"time"` // ms; never before the one before
	Do      string  `json:"do"`
	By      string  `json:"by"` // the key that signs this: a computer's, or a permit's
	Group   string  `json:"group,omitempty"`
	Title   string  `json:"title,omitempty"` // what people call the group
	Member  string  `json:"member,omitempty"`
	Name    string  `json:"name,omitempty"`
	PC      string  `json:"pc,omitempty"` // a computer's key
	PCName  string  `json:"pcname,omitempty"`
	Login   string  `json:"login,omitempty"` // the ssh key that computer logs in with
	Machine string  `json:"machine,omitempty"`
	Host    string  `json:"host,omitempty"` // the machine's ssh host key
	User    string  `json:"user,omitempty"`
	Permit  *permit `json:"permit,omitempty"`
}

// permit lets whoever has the other half of Key make one entry: add themselves, or one more computer of Member.
// It is signed ahead, so that nobody has to be there when it is used.
type permit struct {
	Root   string `json:"root"` // the hash of the group's first entry
	Member string `json:"member"`
	Key    string `json:"key"`
	Until  int64  `json:"until"`
	By     string `json:"by"`
	Sig    string `json:"sig"`
}

// signedEntry has the entry as text, since it is the text that is signed.
type signedEntry struct {
	Body string `json:"body"`
	Sig  string `json:"sig"`
}

type rosterMember struct {
	Name  string              `json:"name"`
	Admin bool                `json:"admin"`
	PCs   map[string]rosterPC `json:"pcs"` // by the computer's key
}

type rosterPC struct {
	Name  string `json:"name"`
	Login string `json:"login"`
}

type rosterMachine struct {
	Name string `json:"name"`
	Host string `json:"host"`
	User string `json:"user"`
}

// roster is what the entries so far come to.
type roster struct {
	Group    string                   `json:"group"`
	Title    string                   `json:"title"`
	Root     string                   `json:"root"`
	Last     string                   `json:"last"`
	N        int                      `json:"n"` // of the next entry
	Time     int64                    `json:"time"`
	Members  map[string]rosterMember  `json:"members"`
	Machines map[string]rosterMachine `json:"machines"`
	Spent    map[string]bool          `json:"spent"` // the permits that were used
	ever     map[string]bool          // the login keys of everybody who was or is in it
	founder  string
}

var entryFields = map[string]string{
	"found":          "group title member name pc pcname login",
	"add-member":     "member name pc pcname login permit",
	"add-pc":         "member pc pcname login permit",
	"remove-member":  "member",
	"remove-pc":      "member pc",
	"promote":        "member",
	"demote":         "member",
	"add-machine":    "machine name host user",
	"remove-machine": "machine",
	"set-title":      "title",
}

var (
	hexKey   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	personID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	sshKey   = regexp.MustCompile(`^ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI[A-Za-z0-9+/]{43}$`)
	// One line, without what JSON may write in two ways.
	groupTitle = regexp.MustCompile(`^[^\p{C}\x{2028}\x{2029}\x{fffd}<>&"\\]{1,60}$`)
	unixUser   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,31}$`)
)

func (e rosterEntry) fields() map[string]string {
	all := map[string]string{"group": e.Group, "title": e.Title, "pcname": e.PCName, "member": e.Member, "name": e.Name, "pc": e.PC, "login": e.Login,
		"machine": e.Machine, "host": e.Host, "user": e.User}
	if e.Permit != nil {
		all["permit"] = "given"
	}
	maps.DeleteFunc(all, func(_, v string) bool { return v == "" })
	return all
}

// wellFormed looks at the entry alone.
func (e rosterEntry) wellFormed() error {
	want, known := entryFields[e.Do]
	if !known {
		return fmt.Errorf("unknown entry %q", e.Do)
	}
	have := e.fields()
	for f := range strings.FieldsSeq(want) {
		if _, ok := have[f]; !ok {
			return fmt.Errorf("%s without %s", e.Do, f)
		}
		delete(have, f)
	}
	if len(have) > 0 {
		return fmt.Errorf("%s with something else in it", e.Do)
	}
	if !counts(int64(e.N)) || !counts(e.Time) || e.Permit != nil && !counts(e.Permit.Until) {
		return fmt.Errorf("%s with a bad number", e.Do)
	}
	for _, f := range []struct {
		value string
		valid *regexp.Regexp
	}{{e.By, hexKey}, {e.Group, personID}, {e.Title, groupTitle}, {e.PCName, validName}, {e.Member, personID}, {e.Name, validName}, {e.PC, hexKey}, {e.Login, sshKey},
		{e.Machine, hexKey}, {e.Host, sshKey}, {e.User, unixUser}} {
		if f.value != "" && !f.valid.MatchString(f.value) {
			return fmt.Errorf("%s with a bad value", e.Do)
		}
	}
	return nil
}

// counts tells whether JavaScript has this number too.
func counts(n int64) bool { return n >= 0 && n < 1<<53 }

func hashOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

func signedBy(key, sig, text string) bool {
	k, err := hex.DecodeString(key)
	s, serr := hex.DecodeString(sig)
	return err == nil && serr == nil && len(k) == ed25519.PublicKeySize && sig == strings.ToLower(sig) &&
		ed25519.Verify(k, []byte(text), s)
}

func hexPublic(key ed25519.PrivateKey) string {
	return hex.EncodeToString(key.Public().(ed25519.PublicKey))
}

func sign(key ed25519.PrivateKey, text string) string {
	return hex.EncodeToString(ed25519.Sign(key, []byte(text)))
}

const rosterMark = "naviilink roster v1\n"

func (p permit) text() string {
	return strings.Join([]string{"naviilink permit v1", p.Root, p.Member, p.Key, strconv.FormatInt(p.Until, 10)}, "\n")
}

// newPermit is for a new member, or for one more computer of member. key is the public half of the one-time key.
func (r *roster) newPermit(by ed25519.PrivateKey, member, key string, until int64) *permit {
	p := permit{Root: r.Root, Member: member, Key: key, Until: until, By: hexPublic(by)}
	p.Sig = sign(by, p.text())
	return &p
}

// next makes the entry that follows, signed. It does not say whether the others will take it: add does.
func (r *roster) next(key ed25519.PrivateKey, now int64, e rosterEntry) signedEntry {
	e.N, e.Prev, e.Time, e.By = r.N, r.Last, max(now, r.Time), hexPublic(key)
	b, _ := json.Marshal(e)
	return signedEntry{Body: string(b), Sig: sign(key, rosterMark+string(b))}
}

// personOf is the member whose computer has this key.
func (r *roster) personOf(pc string) string {
	for id, m := range r.Members {
		if _, ok := m.PCs[pc]; ok {
			return id
		}
	}
	return ""
}

func (r *roster) admins() int {
	n := 0
	for _, m := range r.Members {
		if m.Admin {
			n++
		}
	}
	return n
}

// add takes the next entry, or says why not and stays as it was.
func (r *roster) add(s signedEntry) error {
	var e rosterEntry
	if err := json.Unmarshal([]byte(s.Body), &e); err != nil {
		return errors.New("not an entry")
	}
	// One way to write each entry, so that everybody who reads it reads the same.
	if b, _ := json.Marshal(e); string(b) != s.Body {
		return errors.New("not written the one way")
	}
	if err := e.wellFormed(); err != nil {
		return err
	}
	if e.N != r.N || e.Prev != r.Last {
		return errors.New("does not follow the last entry")
	}
	if e.Time < r.Time {
		return errors.New("older than the last entry")
	}
	if !signedBy(e.By, s.Sig, rosterMark+s.Body) {
		return errors.New("the signature is wrong")
	}
	if err := r.may(e); err != nil {
		return err
	}
	r.apply(e)
	r.Last = hashOf(s.Body)
	if e.N == 0 {
		r.Root = r.Last
	}
	r.N, r.Time = r.N+1, e.Time
	return nil
}

// may tells whether the one who signed e may do that now.
func (r *roster) may(e rosterEntry) error {
	if (e.Do == "found") != (r.N == 0) {
		return errors.New("a group is founded once, and first")
	}
	if e.Do == "found" {
		if e.By != e.PC {
			return errors.New("founded by another computer")
		}
		return nil
	}
	who := r.personOf(e.By)
	admin := r.Members[who].Admin
	m, exists := r.Members[e.Member]
	if e.PC != "" && e.Permit != nil && r.personOf(e.PC) != "" {
		return errors.New("that computer is in the group already")
	}
	switch e.Do {
	case "add-member":
		if exists {
			return errors.New("already a member")
		}
		return r.permits(e, "")
	case "add-pc":
		if !exists {
			return errors.New("not a member")
		}
		return r.permits(e, e.Member)
	case "add-machine", "remove-machine", "set-title":
		if !admin {
			return errors.New("only an administrator may do that")
		}
		if e.Do == "set-title" {
			return nil
		}
		if _, there := r.Machines[e.Machine]; there != (e.Do == "remove-machine") {
			return errors.New("that machine is there already, or is not there")
		}
		return nil
	}
	if !exists {
		return errors.New("not a member")
	}
	self := who == e.Member && (e.Do == "remove-member" || e.Do == "remove-pc")
	if !admin && !self {
		return errors.New("only an administrator may do that")
	}
	last := m.Admin && r.admins() == 1
	switch e.Do {
	case "promote":
		if m.Admin {
			return errors.New("an administrator already")
		}
	case "demote":
		if !m.Admin {
			return errors.New("not an administrator")
		}
	case "remove-pc":
		if _, ok := m.PCs[e.PC]; !ok {
			return errors.New("not a computer of theirs")
		}
		last = last && len(m.PCs) == 1
	}
	if last && e.Do != "promote" {
		return errors.New("the last administrator has to stay")
	}
	return nil
}

// permits looks at the permit of an entry that adds. member is whose computers it may add, or "" for a new member.
func (r *roster) permits(e rosterEntry, member string) error {
	p := e.Permit
	giver := r.personOf(p.By)
	switch {
	case p.Root != r.Root || p.Member != member || p.Key != e.By || !signedBy(p.By, p.Sig, p.text()):
		return errors.New("not a permit for this")
	case giver == "" || member == "" && !r.Members[giver].Admin || member != "" && giver != member:
		return errors.New("whoever gave the permit may not do that")
	case r.Spent[p.Key]:
		return errors.New("the permit was used already")
	case e.Time > p.Until:
		return errors.New("the permit is over")
	}
	return nil
}

func (r *roster) apply(e rosterEntry) {
	if e.Do == "found" {
		*r = roster{Group: e.Group, Title: e.Title, founder: e.Member, Members: map[string]rosterMember{}, Machines: map[string]rosterMachine{}, Spent: map[string]bool{}, ever: map[string]bool{}}
	}
	if e.Permit != nil {
		r.Spent[e.Permit.Key] = true
	}
	if e.Login != "" {
		r.ever[e.Login] = true
	}
	m := r.Members[e.Member]
	switch e.Do {
	case "found", "add-member":
		r.Members[e.Member] = rosterMember{Name: e.Name, Admin: e.Do == "found", PCs: map[string]rosterPC{e.PC: {e.PCName, e.Login}}}
	case "add-pc":
		m.PCs[e.PC] = rosterPC{e.PCName, e.Login}
	case "remove-pc":
		delete(m.PCs, e.PC)
	case "remove-member":
		delete(r.Members, e.Member)
	case "promote", "demote":
		m.Admin = e.Do == "promote"
		r.Members[e.Member] = m
	case "add-machine":
		r.Machines[e.Machine] = rosterMachine{Name: e.Name, Host: e.Host, User: e.User}
	case "remove-machine":
		delete(r.Machines, e.Machine)
	case "set-title":
		r.Title = e.Title
	}
}

// follow takes what the relay has after what is known here. It keeps what was good before the first bad entry.
func (r *roster) follow(entries []signedEntry) error {
	for _, s := range entries {
		if err := r.add(s); err != nil {
			return fmt.Errorf("entry %d of the group's roster: %w", r.N, err)
		}
	}
	return nil
}

const memberMark = "member:"

// keyLines puts the members' keys among the lines of authorized_keys of the machine id. Lines of guests and others stay.
// A line that add wrote for a member goes: it would let them in after they were removed. Those of the founder's other
// computers, which the roster does not know, stay for as long as the founder does.
func (r *roster) keyLines(id string, lines []string) []string {
	kept := slices.DeleteFunc(slices.Clone(lines), func(l string) bool {
		f := strings.Fields(l)
		if len(f) > 0 && strings.HasPrefix(f[len(f)-1], memberMark) {
			return true
		}
		if _, stays := r.Members[r.founder]; r.founder != "" && !stays && writtenByAdd(l) {
			return true
		}
		return slices.ContainsFunc(slices.Collect(maps.Keys(r.ever)), func(login string) bool { return samePublicKey(l, login) })
	})
	if _, ours := r.Machines[id]; !ours {
		return kept
	}
	var now []string
	for _, m := range r.Members {
		for _, pc := range m.PCs {
			now = append(now, pc.Login+" "+memberMark+m.Name)
		}
	}
	slices.Sort(now)
	return append(kept, now...)
}
