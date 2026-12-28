package main

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// forgetful gives the test its own place to remember in. The function it returns is logging out.
func forgetful(t *testing.T) func() {
	t.Helper()
	old := rememberKey
	rememberKey = `Software\nlink-test`
	t.Setenv("TEST_REMEMBER", rememberKey)
	forget := func() { registry.DeleteKey(registry.CURRENT_USER, rememberKey) }
	forget()
	t.Cleanup(func() { forget(); rememberKey = old })
	return forget
}

func TestThePassphraseIsNotKeptReadable(t *testing.T) {
	forgetful(t)
	if err := remember(nil, "sesame"); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, rememberKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if b, _, err := k.GetBinaryValue("passphrase"); err != nil || strings.Contains(string(b), "sesame") {
		t.Fatalf("%q %v", b, err)
	}
	// Windows refuses a key that outlives logging out under one that does not: the proof that ours is volatile.
	if sub, _, err := registry.CreateKey(registry.CURRENT_USER, rememberKey+`\x`, registry.READ); err == nil {
		sub.Close()
		registry.DeleteKey(registry.CURRENT_USER, rememberKey+`\x`)
		t.Fatal("it would still be there after logging out")
	}
	if pass, ok := recall(); !ok || pass != "sesame" {
		t.Fatalf("%q", pass)
	}
}

func TestOnlySSHsQuestionIsAnswered(t *testing.T) {
	forgetful(t)
	remember(nil, "sesame")
	q := "Enter passphrase for key 'x': "
	if answerSSH([]string{q}) {
		t.Error("answered without the mark")
	}
	t.Setenv(askpassMark, "1")
	for _, args := range [][]string{{}, {"connect", "box"}, {"box's password: "}, {q, "x"}} {
		if answerSSH(args) {
			t.Errorf("answered %q", args)
		}
	}
	if !answerSSH([]string{q}) {
		t.Error("did not answer ssh")
	}
}

func useRememberKey(k string) { rememberKey = k }

// Windows has its own ssh, and Git brings another.
func sshPrograms() []string {
	return []string{`C:\Windows\System32\OpenSSH\ssh.exe`, `C:\Program Files\Git\usr\bin\ssh.exe`}
}
