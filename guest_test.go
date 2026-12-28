package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func publicLine(t *testing.T, key ed25519.PrivateKey) string {
	t.Helper()
	k, err := ssh.NewPublicKey(key.Public())
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

// invited puts an invitation on a machine and returns its number.
func invited(t *testing.T, dir, self string, r guestRequest) string {
	t.Helper()
	r.Do = "add"
	b, _ := json.Marshal(r)
	if err := guestCommand(dir, self, bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`redeem ([0-9a-f]{16})"[^\n]* invite:` + r.Name + `\n`).FindStringSubmatch(keysOf(t, dir))
	if m == nil {
		t.Fatalf("no line for it:\n%s", keysOf(t, dir))
	}
	return m[1]
}

func keysOf(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "authorized_keys"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnInvitationIsGoodOnce(t *testing.T) {
	dir := t.TempDir()
	owner := publicLine(t, testKey(t)) + " nlink@desk"
	if err := allowKey(dir, owner); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	number := invited(t, dir, "/b", guestRequest{Name: "alice", Once: publicLine(t, testKey(t)), Redeem: now.Add(time.Hour), Until: now.Add(2 * time.Hour)})

	// Many at once: one gets in.
	results := make(chan error, 8)
	var all sync.WaitGroup
	for range cap(results) {
		key := publicLine(t, testKey(t))
		all.Go(func() { _, err := redeem(dir, number, strings.NewReader(key), now); results <- err })
	}
	all.Wait()
	close(results)
	in := 0
	for err := range results {
		if err == nil {
			in++
		} else if !errors.Is(err, errUsed) {
			t.Error(err)
		}
	}
	keys := keysOf(t, dir)
	if in != 1 || strings.Count(keys, " guest:alice\n") != 1 || strings.Contains(keys, "invite:") || !strings.HasPrefix(keys, owner+"\n") {
		t.Fatalf("%d got in:\n%s", in, keys)
	}
	if err := removeGuest(dir, "alice"); err != nil || keysOf(t, dir) != owner+"\n" {
		t.Errorf("after removing: %v\n%s", err, keysOf(t, dir))
	}
}

func TestAnInvitationThatIsOverOrTakenBack(t *testing.T) {
	now := time.Now()
	key := publicLine(t, testKey(t))
	dir := t.TempDir()
	r := guestRequest{Name: "alice", Once: publicLine(t, testKey(t)), Redeem: now.Add(time.Hour), Until: now.Add(time.Hour)}
	number := invited(t, dir, "/b", r)
	for name, try := range map[string]func() error{
		"late":            func() error { _, err := redeem(dir, number, strings.NewReader(key), now.Add(time.Hour)); return err },
		"another file":    func() error { _, err := redeem(dir, "../machine", strings.NewReader(key), now); return err },
		"a key and more":  func() error { _, err := redeem(dir, number, strings.NewReader(key+"\n"+key), now); return err },
		"options of ours": func() error { _, err := redeem(dir, number, strings.NewReader(`command="sh" `+key), now); return err },
	} {
		if try() == nil {
			t.Errorf("%s: let in", name)
		}
	}
	if err := removeGuest(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := redeem(dir, number, strings.NewReader(key), now); !errors.Is(err, errUsed) {
		t.Errorf("taken back: %v", err)
	}
}

func TestACommandStaysInItsQuotes(t *testing.T) {
	const command = `echo "a b"; ls`
	k, _, options, _, err := ssh.ParseAuthorizedKey([]byte(keyLine(testPublic(t), "guest:x", time.Now(), command)))
	if err != nil || k == nil || len(options) != 3 || options[0] != "restrict" || options[2] != `command="echo \"a b\"; ls"` {
		t.Errorf("%q %v", options, err)
	}
	for _, bad := range []string{"a\nssh-ed25519 AAAA", `a\`} {
		b, _ := json.Marshal(guestRequest{Do: "add", Name: "x", Once: publicLine(t, testKey(t)), Command: bad})
		if guestCommand(t.TempDir(), "/b", bytes.NewReader(b)) == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func testPublic(t *testing.T) ssh.PublicKey {
	k, err := ssh.NewPublicKey(testKey(t).Public())
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func testInvitation(t *testing.T) invitation {
	return invitation{Relay: "https://relay.example", Name: "box", ID: strings.Repeat("a", 64), User: "admin",
		HostKey: publicLine(t, testKey(t)), Pass: make([]byte, 32), Once: make([]byte, 32), Until: time.Now().Add(time.Hour)}
}

func TestADamagedInvitationIsRefused(t *testing.T) {
	good := testInvitation(t)
	read := func(i invitation) error {
		b, err := json.Marshal(i)
		if err != nil {
			t.Fatal(err)
		}
		_, err = readInvitation(b)
		return err
	}
	if err := read(good); err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func(i *invitation){
		"relay": func(i *invitation) { i.Relay = "http://relay.example" }, "name": func(i *invitation) { i.Name = "../x" },
		"user": func(i *invitation) { i.User = "-oProxyCommand=x" }, "host key": func(i *invitation) { i.HostKey = "" },
		"pass": func(i *invitation) { i.Pass = nil }, "once": func(i *invitation) { i.Once = i.Once[:5] },
	} {
		i := good
		spoil(&i)
		if read(i) == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// TestAGuestLogsIn goes all the way: a real sshd, the real Worker, and the program run by sshd.
func TestAGuestLogsIn(t *testing.T) {
	sshd, err := findSSHD()
	if err != nil {
		t.Skip(err)
	}
	if os.Getenv("NLINK_TEST_RELAY") == "" {
		t.Skip("NLINK_TEST_RELAY is not set")
	}
	relay := os.Getenv("NLINK_TEST_RELAY")
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	c := config{Relay: relay, Token: os.Getenv("NLINK_TEST_TOKEN")}
	if idToken := os.Getenv("NLINK_TEST_ID_TOKEN"); idToken != "" {
		if c, err = register(ctx, c, testKey(t), idToken); err != nil {
			t.Fatal(err)
		}
	}

	// The machine. sshd runs commands with this user's own home, so the program is started with another.
	home := t.TempDir()
	dir := filepath.Join(home, ".nlink")
	bin, self := filepath.Join(home, "nlink"), filepath.Join(home, "run")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.WriteFile(self, fmt.Appendf(nil, "#!/bin/sh\nHOME='%s' exec '%s' \"$@\"\n", home, bin), 0o755); err != nil {
		t.Fatal(err)
	}
	hostKey, err := ensureHostKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	conf := filepath.Join(dir, "sshd_config")
	if err := writePrivate(conf, []byte(sshdConfig(dir, port)+"StrictModes no\n")); err != nil {
		t.Fatal(err)
	}
	server := exec.CommandContext(ctx, sshd, "-D", "-e", "-f", conf)
	server.Stderr = &loginWatcher{dir: dir, out: io.Discard}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { server.Process.Kill(); server.Wait() }()
	key, id := enrolled(t, ctx, c)
	go serve(ctx, machineOf(c), key, net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))

	who, err := exec.Command("id", "-un").Output()
	if err != nil {
		t.Fatal(err)
	}
	give := func(name, command string, length time.Duration, welcome ...string) invitation {
		until := time.Now().Add(length)
		i := invitation{Relay: relay, Name: "box", ID: id, User: strings.TrimSpace(string(who)), HostKey: hostKey,
			Pass: testKey(t).Seed(), Once: testKey(t).Seed(), Until: until}
		q := url.Values{"id": {id}, "pc": {machineID(ed25519.NewKeyFromSeed(i.Pass))}, "name": {name}, "until": {fmt.Sprint(until.UnixMilli())}}
		if err := c.call(ctx, http.MethodPut, "/guest?"+q.Encode(), nil, nil); err != nil {
			t.Fatal(err)
		}
		invited(t, dir, self, guestRequest{Name: name, Once: publicLine(t, ed25519.NewKeyFromSeed(i.Once)), Until: until, Redeem: until, Command: command, Welcome: strings.Join(welcome, "")})
		return i
	}
	// The guest, on a computer that has never logged in.
	t.Setenv("NLINK_CONFIG", filepath.Join(t.TempDir(), "link.json"))
	guestRuns := func(name, command string) (string, int, error) {
		all, err := loadMachines()
		if err != nil {
			t.Fatal(err)
		}
		path, _ := guestKeyPath(name)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := ssh.ParseRawPrivateKey(b)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		code, err := runOver(ctx, name, all[name], *raw.(*ed25519.PrivateKey), command, strings.NewReader("typed"), &out, io.Discard)
		return out.String(), code, err
	}

	codeFor := func(i invitation) string {
		code := newCode()
		if err := c.leave(ctx, code, i, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		return code
	}
	i := give("alice", "", time.Hour)
	code := codeFor(i)
	for range 100 { // until the machine waits
		ws, err := i.pass().dialMachine(ctx, "box", id)
		if err == nil {
			ws.CloseNow()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	// The key in the line runs nothing but the exchange.
	m := machine{ID: id, User: i.User, HostKey: hostKey, Guest: &guestPass{Relay: relay, Pass: i.Pass, Until: i.Until}}
	var out bytes.Buffer
	if _, err := runOver(ctx, "box", m, ed25519.NewKeyFromSeed(i.Once), "echo broke-out", strings.NewReader("nonsense"), &out, io.Discard); err != nil || strings.Contains(out.String(), "broke-out") {
		t.Fatalf("%v %s", err, out.String())
	}
	if err := join(ctx, []string{code, "--relay", relay}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, code, err := guestRuns("box", "cat; exit 7"); got != "typed" || code != 7 || err != nil {
		t.Errorf("got %q %d %v", got, code, err)
	}
	if err := join(ctx, []string{code, "--name", "again", "--relay", relay}, io.Discard); !errors.Is(err, errInvitationUsed) {
		t.Errorf("a second use: %v", err)
	}
	gone := give("gone", "", time.Hour)
	q := url.Values{"id": {id}, "pc": {machineID(ed25519.NewKeyFromSeed(gone.Pass))}}
	if err := c.call(ctx, http.MethodDelete, "/guest?"+q.Encode(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := join(ctx, []string{codeFor(gone), "--name", "gone", "--relay", relay}, io.Discard); !errors.Is(err, errInvitationOver) {
		t.Errorf("one that was taken back: %v", err)
	}

	one := give("one", "echo only this", time.Hour, `echo "to do: a \"b\""; echo hidden >&2; printf 'and\nthis'; exit 3`)
	var said bytes.Buffer
	if err := join(ctx, []string{codeFor(one), "--name", "one", "--relay", relay}, &said); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(said.String(), "\n\nto do: a \"b\"\nand\nthis\n") {
		t.Errorf("join did not end with the welcome:\n%s", said.String())
	}
	// A join that cannot show it must not use it up; one that waits for it must not wait for ever.
	ran := filepath.Join(home, "ran")
	old := give("old", "", time.Hour, "touch '"+ran+"'")
	m.Guest.Pass = old.Pass
	out.Reset()
	if _, err := runOver(ctx, "box", m, ed25519.NewKeyFromSeed(old.Once), "redeem", strings.NewReader(publicLine(t, testKey(t))), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := readAnswer(out.Bytes()); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the welcome ran for a join that does not show it")
	}
	slow := give("slow", "", time.Hour, "echo first; sleep 60")
	said.Reset()
	if err := join(ctx, []string{codeFor(slow), "--name", "slow", "--relay", relay}, &said); err != nil || !strings.HasSuffix(said.String(), "\nfirst\n") {
		t.Errorf("%v:\n%s", err, said.String())
	}
	if got, _, err := guestRuns("one", "echo something else"); got != "only this\n" || err != nil {
		t.Errorf("got %q %v", got, err)
	}

	// The whole of it in one line, on a computer without nlink.
	if c.givesProgram(ctx, "/join") {
		sh := func(command string) string {
			cmd := exec.CommandContext(ctx, "sh", "-c", command)
			cmd.Env = []string{"HOME=" + filepath.Join(home, "two"), "PATH=" + os.Getenv("PATH")}
			b, err := cmd.CombinedOutput()
			if err != nil {
				t.Errorf("%v\n%s", err, b)
			}
			return string(b)
		}
		sh("curl -fsSL " + relay + "/join | sh -s -- " + codeFor(give("two", "", time.Hour)) + " --name two")
		if got := sh(`"$HOME"/.nlink/bin/nlink two 'echo in'`); !strings.HasSuffix(got, "in\n") {
			t.Errorf("got %q", got)
		}
		// In two steps, with the invitation on stdin.
		sh("curl -fsSL " + relay + "/join -o ~/join.sh; echo " + codeFor(give("three", "", time.Hour)) + " | sh ~/join.sh - --name three")
		if got := sh(`"$HOME"/.nlink/bin/nlink three 'echo in'`); !strings.HasSuffix(got, "in\n") {
			t.Errorf("got %q", got)
		}
	} else {
		t.Log("not tried with the script: this relay has no /join")
	}

	// Taken off the machine, though the relay still lets them pass.
	if err := removeGuest(dir, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := guestRuns("box", "true"); err == nil {
		t.Error("a guest whose key was removed got in")
	}
	b, _ := os.ReadFile(recordPath(dir, time.Now()))
	if !strings.Contains(string(b), `"event":"login"`) || !strings.Contains(string(b), "guest:alice") {
		t.Errorf("the record does not say who came:\n%s", b)
	}
}
