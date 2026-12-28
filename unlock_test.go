package main

import (
	"os"
	"testing"

	"golang.org/x/crypto/ssh"
)

// typing answers the prompts in order, and fails the test if there are more of them.
func typing(t *testing.T, answers ...string) *int {
	t.Helper()
	old, n := ask, 0
	t.Cleanup(func() { ask = old })
	ask = func(prompt string) (string, error) {
		if n == len(answers) {
			t.Errorf("asked once too often: %s", prompt)
			return "", errNoTerminal
		}
		n++
		return answers[n-1], nil
	}
	return &n
}

func TestThePassphraseIsTypedOnlyWhenTheKeyIsMade(t *testing.T) {
	tempHome(t)
	forgetful(t)
	n := typing(t, "one", "other", "right", "right")
	pub, err := ensureLoginKey()
	if err != nil || *n != 4 {
		t.Fatalf("%d prompts, %v", *n, err)
	}
	path, _ := loginKeyPath()
	b, _ := os.ReadFile(path)
	k, err := ssh.ParsePrivateKeyWithPassphrase(b, []byte("right"))
	if err != nil {
		t.Fatal(err)
	}
	if p, _, _, _, err := ssh.ParseAuthorizedKey([]byte(pub)); err != nil || string(p.Marshal()) != string(k.PublicKey().Marshal()) {
		t.Fatalf("the .pub is another key's: %v", err)
	}
	unlock()
	unlock()
	if *n != 4 {
		t.Fatalf("asked again: %d prompts", *n)
	}
}

func TestAfterLoggingOutItIsAskedForOnce(t *testing.T) {
	tempHome(t)
	forget := forgetful(t)
	typing(t, "right", "right")
	if _, err := ensureLoginKey(); err != nil {
		t.Fatal(err)
	}
	forget()
	n := typing(t, "wrong", "right")
	unlock()
	unlock()
	if *n != 2 {
		t.Fatalf("%d prompts", *n)
	}
}

func TestAKeyWithoutAPassphraseIsNeverAskedAbout(t *testing.T) {
	tempHome(t)
	forgetful(t)
	typing(t, "")
	if _, err := ensureLoginKey(); err != nil {
		t.Fatal(err)
	}
	if env := unlock(); env != nil {
		t.Fatalf("%v", env)
	}
}
