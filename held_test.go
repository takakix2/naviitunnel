package main

import (
	"slices"
	"strings"
	"testing"
)

// A machine that was in a group is added again, by someone who was in it.
func TestStartOverKeepsWhoeverAddsIt(t *testing.T) {
	ts := &trials{t: t, r: &roster{}}
	boss, bob := newTestPC(t), newTestPC(t)
	id := strings.Repeat("a1", 32)
	ts.same("founded", true, boss, rosterEntry{Do: "found", Group: "g", Title: "t", Member: "uid-boss", Name: "boss", PC: boss.id(), PCName: "pc", Login: boss.login})
	ts.same("a machine", true, boss, rosterEntry{Do: "add-machine", Machine: id, Name: "web01", Host: boss.login, User: "admin"})
	ts.try("in", true, ts.invite(boss, "", 5000)(rosterEntry{Do: "add-member", Member: "uid-bob", Name: "bob", PC: bob.id(), PCName: "pc", Login: bob.login}))
	h := heldRoster{Root: ts.r.Root, Entries: ts.log}

	dir := t.TempDir()
	has := func(p testPC) bool { return strings.Contains(keysOf(t, dir), p.login) }
	if _, err := takeRoster(dir, id, "", h.Entries); err == nil {
		t.Error("the relay alone put the machine into a group")
	}
	if _, err := takeRoster(dir, strings.Repeat("b2", 32), h.Root, h.Entries); err == nil {
		t.Error("a machine took the roster of a group that does not have it")
	}
	if _, err := takeRoster(dir, id, h.Root, h.Entries); err != nil || !has(boss) || !has(bob) {
		t.Fatalf("%v\n%s", err, keysOf(t, dir))
	}
	if _, err := takeRoster(dir, id, strings.Repeat("0", 64), h.Entries); err == nil {
		t.Error("another group took the machine without add")
	}
	if err := startOver(dir, id, bob.login+" nlink@laptop", heldRoster{}); err != nil || has(boss) || !has(bob) {
		t.Fatalf("on his own: %v\n%s", err, keysOf(t, dir))
	}
	if err := startOver(dir, id, boss.login+" nlink@desk", h); err != nil || !has(boss) || !has(bob) {
		t.Fatalf("back in the group: %v\n%s", err, keysOf(t, dir))
	}
	if n := len(slices.DeleteFunc(strings.Split(keysOf(t, dir), "\n"), func(l string) bool { return l == "" })); n != 2 {
		t.Errorf("%d lines:\n%s", n, keysOf(t, dir))
	}
}
