package main

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// bench is a watcher on a machine whose clocks the test sets.
type bench struct {
	*watcher
	did []string
	now time.Time
	up  time.Duration
}

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{now: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}
	b.boot(t.TempDir())
	if err := saveSwitch(b.dir, switchState{}); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *bench) boot(dir string) {
	b.up = 0
	b.watcher = &watcher{dir: dir,
		start: func() error { b.did = append(b.did, "start"); return nil },
		stop:  func() error { b.did = append(b.did, "stop"); return nil },
	}
}

func (b *bench) pass(d time.Duration) { b.now, b.up = b.now.Add(d), b.up+d; b.step(b.now, b.up) }

func (b *bench) openFor(d time.Duration) {
	saveSwitch(b.dir, switchState{Opened: b.now, Until: b.now.Add(d)})
	b.pass(time.Second)
}

func (b *bench) want(t *testing.T, what ...string) {
	t.Helper()
	if !slices.Equal(b.did, what) {
		t.Fatalf("did %v, want %v", b.did, what)
	}
	b.did = nil
}

func TestTheSwitchClosesByItself(t *testing.T) {
	b := newBench(t)
	b.pass(0)
	b.want(t, "stop")
	b.openFor(8 * time.Hour)
	b.want(t, "start")
	b.pass(7 * time.Hour)
	b.want(t)
	b.pass(time.Hour)
	b.want(t, "stop")
	if e := recent(b.dir, 9); len(e) != 1 || e[0].What != "closed" || e[0].By != "time" {
		t.Fatalf("%v", e)
	}
	b.pass(time.Second)
	if e := recent(b.dir, 9); len(e) != 1 {
		t.Fatalf("recorded twice: %v", e)
	}
}

// close stops the units by itself, so the watcher has to start them even if it never saw the switch closed.
func TestClosedAndOpenedAgainBetweenTwoLooks(t *testing.T) {
	b := newBench(t)
	b.openFor(time.Hour)
	b.did = nil
	b.now = b.now.Add(time.Millisecond)
	b.openFor(time.Hour)
	b.want(t, "start")
	b.pass(time.Second)
	b.want(t)
}

func TestARestartDoesNotProlongIt(t *testing.T) {
	b := newBench(t)
	b.openFor(8 * time.Hour)
	b.pass(6 * time.Hour)
	b.did = nil
	b.boot(b.dir)
	b.pass(0)
	b.want(t, "start") // still within its time
	b.pass(2 * time.Hour)
	b.want(t, "stop")

	b.openFor(time.Hour)
	b.did = nil
	b.now = b.now.Add(24 * time.Hour) // switched off for a day
	b.boot(b.dir)
	b.pass(0)
	b.want(t, "stop")
}

func TestAClockSetBackDoesNotKeepItOpen(t *testing.T) {
	b := newBench(t)
	b.openFor(8 * time.Hour)
	b.did = nil
	b.now = b.now.Add(-time.Minute) // a little: from here only the other clock can tell
	saved, _ := loadSwitch(b.dir)
	saved.Opened = saved.Opened.Add(-time.Hour)
	saveSwitch(b.dir, saved)
	b.pass(8 * time.Hour)
	b.want(t, "stop")

	b.openFor(8 * time.Hour)
	b.did = nil
	b.now = b.now.AddDate(-10, 0, 0) // a dead battery
	b.pass(time.Second)
	b.want(t, "stop")
}

func TestWhateverIsWrongIsClosed(t *testing.T) {
	b := newBench(t)
	b.openFor(time.Hour)
	b.did = nil
	for _, damage := range []func(){
		func() { os.WriteFile(switchPath(b.dir), []byte("{"), 0o600) },
		func() { os.Remove(switchPath(b.dir)) },
	} {
		damage()
		b.pass(time.Second)
		b.want(t, "stop")
		b.openFor(time.Hour)
		b.want(t, "start")
	}
}

func TestAStopThatFailsIsTriedAgain(t *testing.T) {
	b := newBench(t)
	b.openFor(time.Hour)
	b.did = nil
	ok := b.stop
	b.stop = func() error { ok(); return errors.New("no") }
	saveSwitch(b.dir, switchState{})
	b.pass(time.Second)
	b.pass(time.Second)
	b.stop = ok
	b.pass(time.Second)
	b.pass(time.Second)
	b.want(t, "stop", "stop", "stop")
	b.pass(time.Minute)
	b.want(t, "stop") // in case something else started it
}

func TestTheRecordSaysWho(t *testing.T) {
	dir := t.TempDir()
	if err := allowKey(dir, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIC8Gr4OhPjJpj2oKVAqH5Q9IRdx6Zm0UIst55ezTKwzh nlink@laptop"); err != nil {
		t.Fatal(err)
	}
	k := keyFingerprint(t, dir)
	w := &loginWatcher{dir: dir, out: io.Discard}
	log := "Server listening on 127.0.0.1 port 2222.\n" +
		"Accepted publickey for admin from 127.0.0.1 port 41000 ssh2: ED25519 " + k + "\n" +
		"Accepted publickey for admin from 127.0.0.1 port 41001 ssh2: ED25519 SHA256:other\n"
	for _, part := range []string{log[:60], log[60:]} { // a line can come in pieces
		w.Write([]byte(part))
	}
	record(dir, event{What: "logout", Port: "41000"})
	record(dir, event{What: "logout", Port: "39999"}) // never logged in
	var got []string
	for _, e := range recent(dir, 9) {
		got = append(got, e.What+" "+e.By)
	}
	if want := []string{"login nlink@laptop", "login SHA256:other", "logout nlink@laptop"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestUnitsWithASwitch(t *testing.T) {
	u := units("/b", "127.0.0.1:2222", "/usr/sbin/sshd", true)
	if len(u) != 3 {
		t.Fatalf("%v", u)
	}
	for _, name := range []string{serveUnit, sshdUnit} {
		if !strings.Contains(u[name], "BindsTo="+switchUnit) || strings.Contains(u[name], "[Install]") {
			t.Errorf("%s would run without the switch:\n%s", name, u[name])
		}
	}
	if !strings.Contains(u[switchUnit], "[Install]") {
		t.Error("the switch does not start at boot")
	}
	for name, text := range units("/b", "127.0.0.1:2222", "/usr/sbin/sshd", false) {
		if strings.Contains(text, switchUnit) || !strings.Contains(text, "[Install]") {
			t.Errorf("%s:\n%s", name, text)
		}
	}
}
