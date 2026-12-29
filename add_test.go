package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func testPub(t testing.TB) string {
	t.Helper()
	k, err := ssh.NewPublicKey(testKey(t).Public())
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
}

// fakeMachine plays the machine's side of add, with noise from its login shell first.
func fakeMachine(t *testing.T, first addReply, onGo func()) (io.Writer, io.Reader) {
	t.Helper()
	in, toIt := io.Pipe()
	fromIt, out := io.Pipe()
	go func() {
		defer out.Close()
		defer in.Close()
		fmt.Fprintf(out, "Welcome!\n%sLinux x86_64 Shop-Box.lan\n", bannerPrefix)
		r := bufio.NewReader(in)
		var n int
		fmt.Fscanf(r, "%d\n", &n)
		io.CopyN(io.Discard, r, int64(n))
		time.Sleep(20 * time.Millisecond)
		if r.Buffered() > 0 {
			t.Error("more was sent before the program was saved: a Mac's head would take it")
		}
		fmt.Fprintln(out, savedLine)
		line, _ := r.ReadBytes('\n')
		var req addRequest
		if json.Unmarshal(line, &req) != nil || req.Key == "" {
			t.Errorf("bad request: %q", line)
		}
		if strings.Contains(string(line), "secret") {
			t.Errorf("the machine was told the owner's token")
		}
		b, _ := json.Marshal(first)
		out.Write(append(b, '\n'))
		if line, _ := r.ReadString('\n'); line == "go\n" {
			onGo()
			out.Write([]byte("{}\n"))
		}
	}()
	return toIt, fromIt
}

func program(string, string) ([]byte, error) { return []byte("program\n"), nil }

func TestAddEnrollsBeforeTheServiceStarts(t *testing.T) {
	tempHome(t)
	enrolled, started := false, false
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enrolled = r.Method == http.MethodPut
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	id := strings.Repeat("a", 64)
	host := testPub(t)
	in, out := fakeMachine(t, addReply{ID: id, HostKey: host, User: "admin"}, func() {
		started = true
		if !enrolled {
			t.Error("started before the relay knew it")
		}
	})
	name, _, err := addOver(context.Background(), config{Relay: s.URL, Token: "secret"}, "", addRequest{Relay: s.URL, Key: "ssh-ed25519 x"}, in, out, program)
	if err != nil || name != "shop-box" || !started {
		t.Fatalf("%q %v", name, err)
	}
	all, _ := loadMachines()
	if all[name] != (machine{ID: id, User: "admin", HostKey: host}) {
		t.Fatalf("%+v", all)
	}
	known, _ := knownHostsPath()
	if b, _ := os.ReadFile(known); string(b) != id+" "+host+"\n" {
		t.Fatalf("known_hosts: %q", b)
	}
}

func TestAddStopsWhenSomethingIsWrong(t *testing.T) {
	good := addReply{ID: strings.Repeat("a", 64), HostKey: testPub(t), User: "admin"}
	for name, c := range map[string]struct {
		change func(*addReply)
		status int
	}{
		"the machine said no":           {func(m *addReply) { m.Error = "no sshd" }, 204},
		"no host key":                   {func(m *addReply) { m.HostKey = "" }, 204},
		"a user that is an ssh option":  {func(m *addReply) { m.User = "-oProxyCommand=x" }, 204},
		"an id that is not one":         {func(m *addReply) { m.ID = "x" }, 204},
		"the relay refused":             {func(*addReply) {}, 401},
		"the name is another machine's": {func(m *addReply) { m.ID = strings.Repeat("b", 64) }, 204},
	} {
		t.Run(name, func(t *testing.T) {
			tempHome(t)
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(c.status) }))
			defer s.Close()
			before := map[string]machine{}
			if strings.Contains(name, "another machine's") {
				before["box"] = machine{ID: good.ID}
			}
			if err := saveMachines(before); err != nil {
				t.Fatal(err)
			}
			m := good
			c.change(&m)
			in, out := fakeMachine(t, m, func() { t.Error("the service was started") })
			if _, _, err := addOver(context.Background(), config{Relay: s.URL, Token: "t"}, "box", addRequest{Relay: s.URL, Key: "ssh-ed25519 x"}, in, out, program); err == nil {
				t.Error("no error")
			}
			in.(io.Closer).Close()
			if all, _ := loadMachines(); len(all) != len(before) || all["box"] != before["box"] {
				t.Errorf("the list changed: %v", all)
			}
		})
	}
}

func TestAllowKeyAddsOnceAndKeepsOthers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "authorized_keys")
	a, b := testPub(t), testPub(t)
	if err := os.WriteFile(path, []byte("# mine\n"+a+" first"), 0o600); err != nil { // no newline at the end
		t.Fatal(err)
	}
	for range 2 {
		if err := allowKey(filepath.Dir(path), b+" nlink@laptop"); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(path)
	if want := "# mine\n" + a + " first\n" + b + " nlink@laptop\n"; string(got) != want {
		t.Fatalf("%q", got)
	}
	for _, bad := range []string{"", "x", `command="x" ` + a, a + "\n" + b} {
		if allowKey(filepath.Dir(path), bad) == nil {
			t.Errorf("took %q", bad)
		}
	}
}

func TestALoginThroughTheRelayIsRecognized(t *testing.T) {
	for c, want := range map[string]bool{
		"127.0.0.1 50000 127.0.0.1 2222": true,
		"10.0.0.5 50000 10.0.0.3 22":     false,
		"127.0.0.1 50000 127.0.0.1 22":   false,
		"":                               false,
	} {
		if throughRelay(c, 2222) != want {
			t.Errorf("%q", c)
		}
	}
	if throughRelay("127.0.0.1 50000 127.0.0.1 0", 0) {
		t.Error("a machine without our sshd")
	}
}

func TestSSHTakesOnlyTheKnownHostKey(t *testing.T) {
	tempHome(t)
	if _, err := sshTo("box", machine{ID: "x"}); err == nil {
		t.Fatal("a machine whose host key was never learned")
	}
	cmd, err := sshTo("box", machine{ID: "x", User: "admin", HostKey: "k"}, "uptime")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"StrictHostKeyChecking=yes", "HostKeyAlias=x", "UpdateHostKeys=no", "IdentitiesOnly=yes"} {
		if !slices.Contains(cmd.Args, want) {
			t.Errorf("missing %s", want)
		}
	}
	if n := len(cmd.Args); !slices.Equal(cmd.Args[n-3:], []string{"admin", "box", "uptime"}) {
		t.Errorf("%v", cmd.Args)
	}
	if got := sshPath("/a b/50%"); got != `"/a b/50%%"` {
		t.Errorf("%s", got)
	}
	if got := sshPath("/a/b"); got != "/a/b" {
		t.Errorf("%s", got)
	}
}

func TestAddingAgainDoesNotChangeTheSwitch(t *testing.T) {
	dir := t.TempDir()
	step := func(mode string, want bool) switchState {
		t.Helper()
		s, err := applyMode(dir, mode)
		if err != nil || hasSwitch(dir) != want {
			t.Fatalf("%q: switch %v, %v", mode, hasSwitch(dir), err)
		}
		return s
	}
	step("", false)
	step("switch", true)
	now := time.Now().Round(0)
	saveSwitch(dir, switchState{Opened: now.Add(-time.Minute), Until: now.Add(time.Hour)})
	if s := step("", true); !s.Until.Equal(now.Add(time.Hour)) {
		t.Fatalf("what its owner opened would be cut short: %v", s)
	}
	if s := step("switch", true); s.Until.IsZero() {
		t.Fatal("it was open")
	}
	step("always", false)
	step("", false)
	if _, err := applyMode(dir, "x"); err == nil {
		t.Fatal("took an unknown mode")
	}
}

func TestACommandIsNotAName(t *testing.T) {
	for _, c := range commands {
		if checkName(c) == nil {
			t.Errorf("%s: nlink %s would be the command", c, c)
		}
	}
}

func TestAMachineStaysWithItsRelay(t *testing.T) {
	path := tempHome(t)
	if err := saveConfig(path, config{Relay: "https://a.example"}); err != nil {
		t.Fatal(err)
	}
	if _, err := setupMachine("https://b.example"); err == nil {
		t.Fatal("moved to another owner's relay")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := setupMachine("https://b.example"); err == nil || errors.Is(err, errNotSetUp) {
		t.Fatalf("a damaged file was replaced: %v", err)
	}
}

func TestKeysLetInAtTheSameTimeAreAllKept(t *testing.T) {
	dir := t.TempDir()
	const many = 8
	errs := make(chan error, many)
	for range many {
		pub, err := ssh.NewPublicKey(testKey(t).Public())
		if err != nil {
			t.Fatal(err)
		}
		go func() { errs <- allowKey(dir, string(ssh.MarshalAuthorizedKey(pub))) }()
	}
	for range many {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, "authorized_keys"))
	if n := strings.Count(string(b), "ssh-ed25519 "); n != many {
		t.Fatalf("%d of %d keys are there", n, many)
	}
}
