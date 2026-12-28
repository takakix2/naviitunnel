package main

import (
	"crypto/ed25519"
	"encoding/json"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type testPC struct {
	key   ed25519.PrivateKey
	login string
}

func newTestPC(t testing.TB) testPC {
	return testPC{testKey(t), strings.Join(strings.Fields(testPub(t))[:2], " ")}
}

func (p testPC) id() string { return hexPublic(p.key) }

func clone(r *roster) *roster {
	c := *r
	c.Members, c.Machines, c.Spent = maps.Clone(r.Members), maps.Clone(r.Machines), maps.Clone(r.Spent)
	for id, m := range c.Members {
		m.PCs = maps.Clone(m.PCs)
		c.Members[id] = m
	}
	return &c
}

// A trial is one entry put to a roster made of the entries before it. The relay is asked the same: see relay/test/roster.test.mjs.
type trial struct {
	What  string        `json:"what"`
	Log   []signedEntry `json:"log"`
	Entry signedEntry   `json:"entry"`
	Good  bool          `json:"good"`
	After *roster       `json:"after,omitempty"`
}

type trials struct {
	t   testing.TB
	r   *roster
	log []signedEntry
	all []trial
}

func (ts *trials) try(what string, good bool, s signedEntry) {
	ts.t.Helper()
	before, _ := json.Marshal(ts.r)
	tr := trial{What: what, Log: append([]signedEntry{}, ts.log...), Entry: s, Good: good}
	err := ts.r.add(s)
	if (err == nil) != good {
		ts.t.Errorf("%s: %v", what, err)
	}
	if err == nil {
		ts.log = append(ts.log, s)
		tr.After = clone(ts.r)
	} else if after, _ := json.Marshal(ts.r); string(after) != string(before) {
		ts.t.Errorf("%s: refused, and yet it changed something", what)
	}
	ts.all = append(ts.all, tr)
}

func (ts *trials) same(what string, good bool, by testPC, e rosterEntry) {
	ts.t.Helper()
	ts.try(what, good, ts.r.next(by.key, 1000, e))
}

func (ts *trials) resigned(by testPC, body string) signedEntry {
	return signedEntry{Body: body, Sig: sign(by.key, rosterMark+body)}
}

// invite makes a permit and the entry of someone who uses it.
func (ts *trials) invite(giver testPC, member string, until int64) func(e rosterEntry) signedEntry {
	once := testKey(ts.t)
	p := ts.r.newPermit(giver.key, member, hexPublic(once), until)
	return func(e rosterEntry) signedEntry {
		e.Permit = p
		return ts.r.next(once, 1000, e)
	}
}

func rosterTrials(t testing.TB) *trials {
	ts := &trials{t: t, r: &roster{}}
	boss, bob, bob2, eve, stranger := newTestPC(t), newTestPC(t), newTestPC(t), newTestPC(t), newTestPC(t)
	host := newTestPC(t).login
	web, db := strings.Repeat("a1", 32), strings.Repeat("b2", 32)
	found := rosterEntry{Do: "found", Title: "みどり工業 (東京)", Group: "uid-boss", Member: "uid-boss", Name: "boss", PC: boss.id(), PCName: "pc", Login: boss.login}
	addWeb := rosterEntry{Do: "add-machine", Machine: web, Name: "web01", Host: host, User: "admin"}
	addDB := rosterEntry{Do: "add-machine", Machine: db, Name: "db01", Host: host, User: "admin"}
	bobIn := rosterEntry{Do: "add-member", Member: "uid-bob", Name: "bob", PC: bob.id(), PCName: "pc", Login: bob.login}
	eveIn := rosterEntry{Do: "add-member", Member: "uid-eve", Name: "eve", PC: eve.id(), PCName: "pc", Login: eve.login}

	ts.same("a machine before there is a group", false, boss, addWeb)
	ts.same("founded for another computer", false, stranger, found)
	ts.same("founded", true, boss, found)
	ts.same("founded twice", false, boss, found)
	ts.same("a stranger adds a machine", false, stranger, addWeb)
	ts.same("the administrator adds a machine", true, boss, addWeb)
	ts.same("the same machine again", false, boss, addWeb)

	// Writing.
	good := ts.r.next(boss.key, 1000, addDB)
	ts.try("a changed name", false, signedEntry{strings.Replace(good.Body, "db01", "db02", 1), good.Sig})
	ts.try("a signature in capitals", false, signedEntry{good.Body, strings.ToUpper(good.Sig)})
	ts.try("no signature", false, signedEntry{good.Body, ""})
	for what, body := range map[string]string{
		"a space":                  strings.Replace(good.Body, ",", ", ", 1),
		"an unknown field":         strings.Replace(good.Body, `{"n"`, `{"x":1,"n"`, 1),
		"a field in capital":       strings.Replace(good.Body, `"name"`, `"Name"`, 1),
		"a field twice":            strings.Replace(good.Body, `"name":"db01"`, `"name":"web09","name":"db01"`, 1),
		"an escaped letter":        strings.Replace(good.Body, "db01", `\u0064b01`, 1),
		"an empty field":           strings.Replace(good.Body, `"name"`, `"member":"","name"`, 1),
		"a field too many":         strings.Replace(good.Body, `"name"`, `"member":"uid-boss","name"`, 1),
		"a field missing":          strings.Replace(good.Body, `,"user":"admin"`, "", 1),
		"another order":            strings.TrimSuffix(strings.Replace(good.Body, `"name":"db01",`, "", 1), "}") + `,"name":"db01"}`,
		"a new line in a name":     strings.Replace(good.Body, "db01", `db01\n`, 1),
		"a user that is an option": strings.Replace(good.Body, `"admin"`, `"-oProxyCommand"`, 1),
		"a time beyond numbers":    strings.Replace(good.Body, `"time":1000`, `"time":9007199254740993`, 1),
		"a time as 1e3":            strings.Replace(good.Body, `"time":1000`, `"time":1e3`, 1),
		"a time before":            strings.Replace(good.Body, `"time":1000`, `"time":999`, 1),
		"a number as text":         strings.Replace(good.Body, `"time":1000`, `"time":"1000"`, 1),
		"another number":           strings.Replace(good.Body, `"n":2`, `"n":3`, 1),
		"another before it":        strings.Replace(good.Body, ts.r.Last, ts.r.Root, 1),
		"an unknown kind":          strings.Replace(good.Body, "add-machine", "constructor", 1),
		"null for a permit":        strings.TrimSuffix(good.Body, "}") + `,"permit":null}`,
		"an empty permit":          strings.TrimSuffix(good.Body, "}") + `,"permit":{}}`,
		"null":                     "null",
		"a list":                   "[]",
		"nothing":                  "",
		"something after it":       good.Body + " ",
	} {
		if body == good.Body {
			t.Fatalf("%s: the same as the good one", what)
		}
		ts.try(what, false, ts.resigned(boss, body))
	}
	ts.try("written well", true, good)
	ts.try("the same entry again", false, good)

	// Invitations.
	ts.same("in without a permit", false, bob, bobIn)
	ts.try("a permit that a stranger gave", false, ts.invite(stranger, "", 5000)(bobIn))
	ts.try("a permit that is over", false, ts.invite(boss, "", 999)(bobIn))
	forPC := bobIn
	forPC.Permit = ts.r.newPermit(boss.key, "uid-boss", hexPublic(bob.key), 5000)
	ts.same("a permit for a computer, used for a member", false, bob, forPC)
	changed := ts.r.newPermit(boss.key, "", hexPublic(bob.key), 999)
	changed.Until = 5000
	forPC.Permit = changed
	ts.same("a permit made longer", false, bob, forPC)
	forPC.Permit = ts.r.newPermit(boss.key, "", hexPublic(eve.key), 5000)
	ts.same("a permit without its key", false, bob, forPC)
	elsewhere := clone(ts.r)
	elsewhere.Root = strings.Repeat("d4", 32)
	forPC.Permit = elsewhere.newPermit(boss.key, "", hexPublic(bob.key), 5000)
	ts.same("a permit for another group", false, bob, forPC)
	bobs := ts.invite(boss, "", 5000)
	sameKey := bobIn
	sameKey.PC = boss.id()
	ts.try("in with a computer that is there", false, bobs(sameKey))
	proto := bobIn
	proto.Member = "__proto__"
	ts.try("called __proto__", true, ts.invite(boss, "", 5000)(proto))
	ts.same("out again", true, boss, rosterEntry{Do: "remove-member", Member: "__proto__"})
	ts.try("in with a permit", true, bobs(bobIn))
	ts.try("the permit a second time", false, bobs(eveIn))
	ts.try("a member twice", false, ts.invite(boss, "", 5000)(rosterEntry{Do: "add-member", Member: "uid-bob", Name: "bob", PC: eve.id(), PCName: "pc", Login: eve.login}))

	// What a member may do.
	addBob2 := rosterEntry{Do: "add-pc", Member: "uid-bob", PC: bob2.id(), PCName: "pc", Login: bob2.login}
	ts.try("a member invites", false, ts.invite(bob, "", 5000)(eveIn))
	ts.same("a member adds a machine", false, bob, rosterEntry{Do: "add-machine", Machine: strings.Repeat("c3", 32), Name: "own", Host: host, User: "admin"})
	ts.same("a member removes a machine", false, bob, rosterEntry{Do: "remove-machine", Machine: web})
	ts.same("a member promotes himself", false, bob, rosterEntry{Do: "promote", Member: "uid-bob"})
	ts.same("a member removes the administrator", false, bob, rosterEntry{Do: "remove-member", Member: "uid-boss"})
	ts.try("a member adds a computer to another", false, ts.invite(bob, "uid-boss", 5000)(rosterEntry{Do: "add-pc", Member: "uid-boss", PC: bob2.id(), PCName: "pc", Login: bob2.login}))
	ts.try("the administrator adds a computer to a member", false, ts.invite(boss, "uid-bob", 5000)(addBob2))
	ts.try("a member adds a computer of his own", true, ts.invite(bob, "uid-bob", 5000)(addBob2))
	ts.same("and takes it out with it", true, bob2, rosterEntry{Do: "remove-pc", Member: "uid-bob", PC: bob2.id()})
	ts.same("which can do nothing any more", false, bob2, rosterEntry{Do: "remove-member", Member: "uid-bob"})

	// Administrators.
	ts.same("the last administrator steps down", false, boss, rosterEntry{Do: "demote", Member: "uid-boss"})
	ts.same("the last administrator leaves", false, boss, rosterEntry{Do: "remove-member", Member: "uid-boss"})
	ts.same("the last administrator's only computer", false, boss, rosterEntry{Do: "remove-pc", Member: "uid-boss", PC: boss.id()})
	ts.same("a member is promoted", true, boss, rosterEntry{Do: "promote", Member: "uid-bob"})
	ts.same("someone who is not there is promoted", false, boss, rosterEntry{Do: "promote", Member: "uid-eve"})
	ts.same("another's computer is taken out", false, boss, rosterEntry{Do: "remove-pc", Member: "uid-bob", PC: boss.id()})
	ts.same("promoted twice", false, boss, rosterEntry{Do: "promote", Member: "uid-bob"})
	early := ts.invite(boss, "", 5000)
	ts.same("the new one demotes the first", true, bob, rosterEntry{Do: "demote", Member: "uid-boss"})
	ts.same("who adds a machine no more", false, boss, rosterEntry{Do: "remove-machine", Machine: web})
	ts.try("and whose permit from before is void", false, early(eveIn))
	ts.same("demoted twice", false, bob, rosterEntry{Do: "demote", Member: "uid-boss"})
	ts.try("the new one invites", true, ts.invite(bob, "", 5000)(eveIn))
	ts.same("a member names the group", false, eve, rosterEntry{Do: "set-title", Title: "Eve's"})
	ts.same("an administrator names the group", true, bob, rosterEntry{Do: "set-title", Title: "Bob's 会社 🏠"})
	for _, bad := range []string{"a\nb", "a<b", "a&b", `a"b`, `a\b`, "a\u2028b", "a\u200bb", "a\ufffdb", strings.Repeat("あ", 61)} {
		ts.same("a name that is not one line of text: "+strconv.Quote(bad), false, bob, rosterEntry{Do: "set-title", Title: bad})
	}
	ts.same("a long name", true, bob, rosterEntry{Do: "set-title", Title: strings.Repeat("🏠", 60)})
	ts.same("a machine goes", true, bob, rosterEntry{Do: "remove-machine", Machine: db})
	ts.same("a machine that is not there", false, bob, rosterEntry{Do: "remove-machine", Machine: db})
	pending := ts.invite(eve, "uid-eve", 5000)
	ts.same("a member is removed", true, bob, rosterEntry{Do: "remove-member", Member: "uid-eve"})
	ts.try("and comes back by an own permit", false, pending(rosterEntry{Do: "add-pc", Member: "uid-eve", PC: eve.id(), PCName: "pc", Login: eve.login}))
	ts.same("a member leaves", true, boss, rosterEntry{Do: "remove-member", Member: "uid-boss"})
	return ts
}

func TestRoster(t *testing.T) {
	ts := rosterTrials(t)
	if out := os.Getenv("NLINK_ROSTER_TRIALS"); out != "" { // for the relay's test
		b, err := json.Marshal(ts.all)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A machine that was off gets there by the entries it missed, and the relay cannot lead it elsewhere.
func TestRosterCatchesUp(t *testing.T) {
	ts := rosterTrials(t)
	for at := 1; at < len(ts.log); at++ {
		off := &roster{}
		if err := off.follow(ts.log[:at]); err != nil {
			t.Fatal(err)
		}
		if at+1 < len(ts.log) {
			if clone(off).follow(ts.log[at+1:]) == nil {
				t.Errorf("at %d: one left out, and not noticed", at)
			}
		}
		if err := off.follow(ts.log[at:]); err != nil {
			t.Fatalf("at %d: %v", at, err)
		}
		if a, b := toJSON(off), toJSON(ts.r); a != b {
			t.Errorf("at %d:\n%s\n%s", at, a, b)
		}
	}
	other := rosterTrials(t)
	if clone(ts.r).follow(other.log) == nil {
		t.Error("followed another group")
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestRosterKeyLines(t *testing.T) {
	ts := &trials{t: t, r: &roster{}}
	boss, bob := newTestPC(t), newTestPC(t)
	ts.same("founded", true, boss, rosterEntry{Do: "found", Title: "みどり工業 (東京)", Group: "g", Member: "uid-boss", Name: "boss", PC: boss.id(), PCName: "pc", Login: boss.login})
	ts.try("in", true, ts.invite(boss, "", 5000)(rosterEntry{Do: "add-member", Member: "uid-bob", Name: "bob", PC: bob.id(), PCName: "pc", Login: bob.login}))
	guest := `restrict,expiry-time="20300101000000" ` + newTestPC(t).login + " guest:muse"
	id := strings.Repeat("a1", 32)
	ts.same("a machine", true, boss, rosterEntry{Do: "add-machine", Machine: id, Name: "web01", Host: boss.login, User: "admin"})
	lines := ts.r.keyLines(id, []string{"# mine", guest, bob.login + " nlink@laptop"})
	if len(lines) != 4 || lines[0] != "# mine" || lines[1] != guest || !slices.Contains(lines, bob.login+" member:bob") {
		t.Fatalf("%q", lines)
	}
	if again := ts.r.keyLines(id, lines); !slices.Equal(again, lines) {
		t.Errorf("not the same twice: %q", again)
	}
	ts.same("out", true, boss, rosterEntry{Do: "remove-member", Member: "uid-bob"})
	if left := ts.r.keyLines(id, append(lines, bob.login+" nlink@laptop")); len(left) != 3 || slices.ContainsFunc(left, func(l string) bool { return strings.Contains(l, bob.login) }) {
		t.Errorf("%q", left)
	}
}

// Damaged entries, signed again so that only their content can be refused.
func FuzzRoster(f *testing.F) {
	ts := rosterTrials(f)
	boss := newTestPC(f)
	for _, s := range ts.log {
		f.Add(s.Body)
	}
	f.Fuzz(func(t *testing.T, body string) {
		r := &roster{}
		r.add(signedEntry{body, sign(boss.key, rosterMark+body)})
	})
}

func BenchmarkRosterFollow(b *testing.B) {
	r, boss := &roster{}, newTestPC(b)
	var log []signedEntry
	put := func(e rosterEntry) {
		s := r.next(boss.key, 1, e)
		if err := r.add(s); err != nil {
			b.Fatal(err)
		}
		log = append(log, s)
	}
	put(rosterEntry{Do: "found", Title: "みどり工業 (東京)", Group: "g", Member: "uid-boss", Name: "boss", PC: boss.id(), PCName: "pc", Login: boss.login})
	size := 0
	for len(log) < 1000 {
		put(rosterEntry{Do: "add-machine", Machine: hashOf(string(rune(rand.Uint32N(50000))) + toJSON(len(log))), Name: "m", Host: boss.login, User: "admin"})
	}
	for _, s := range log {
		size += len(toJSON(s))
	}
	for b.Loop() {
		if err := (&roster{}).follow(log); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(size)/1000, "bytes/entry")
}
