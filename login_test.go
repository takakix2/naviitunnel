package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// After a login, add asks the machine for a proof and shows it to the relay.
func TestAddAfterALoginCarriesTheMachinesProof(t *testing.T) {
	t.Setenv("NLINK_CONFIG", t.TempDir()+"/link.json")
	machine := testKey(t)
	var shown ownProof
	var auth, query string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, query = r.Header.Get("Authorization"), r.URL.RawQuery
		json.NewDecoder(r.Body).Decode(&shown)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	c := config{Relay: s.URL, Group: "uid-a", key: testKey(t)}

	for _, signs := range []bool{true, false} {
		in, toMachine := io.Pipe()
		fromMachine, out := io.Pipe()
		go func() {
			r := bufio.NewReader(in)
			io.WriteString(out, bannerPrefix+"Linux x86_64 box\n")
			r.ReadString('\n') // the size
			r.ReadString('\n') // the program, which here is one line
			io.WriteString(out, savedLine+"\n")
			line, _ := r.ReadBytes('\n')
			var req addRequest
			json.Unmarshal(line, &req)
			reply := addReply{ID: machineID(machine), HostKey: testPub(t), User: "admin"}
			if signs {
				reply.Proof, _ = proveOwner(machine, s.URL, req.Group, req.TS)
			}
			b, _ := json.Marshal(reply)
			out.Write(append(b, '\n'))
			r.ReadString('\n') // go
			io.WriteString(out, "{}\n")
			io.Copy(io.Discard, r)
		}()
		program := func(string, string) ([]byte, error) { return []byte("x\n"), nil }
		_, _, err := addOver(context.Background(), c, "box", addRequest{Relay: s.URL}, toMachine, fromMachine, program)
		toMachine.Close()
		if !signs {
			if err == nil {
				t.Error("a machine that signed nothing was enrolled")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		id, _ := shown.id()
		if id != machineID(machine) || !strings.HasPrefix(auth, "Link uid-a ") || !strings.Contains(query, "name=box") {
			t.Errorf("shown to the relay: %s, %q, %q", id, auth, query)
		}
	}
}

// Against the real Worker: what only the login path has.
func TestLoginPathRefuses(t *testing.T) {
	ctx, c := realRelay(t)
	if c.Group == "" {
		t.Skip("no NLINK_TEST_ID_TOKEN")
	}
	key, id := enrolled(t, ctx, c)

	stranger := c
	stranger.key = testKey(t)
	if err := stranger.setEnrolled(ctx, id, false); !errors.Is(err, errUnknownComputer) {
		t.Errorf("a computer that never logged in: %v", err)
	}
	old, _ := proveOwner(key, c.Relay, c.Group, time.Now().Add(-time.Hour).Unix())
	if err := c.admit(ctx, "box", id, old); err == nil {
		t.Error("an old proof was taken")
	}
}

// Without add, the owner carries what the machine prints back to where they are.
func TestEnrollByProof(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NLINK_CONFIG", dir+"/link.json")
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("SSH_CONNECTION", "")
	var shown ownProof
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&shown)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	machine, err := setupMachine(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	var printed strings.Builder
	if err := prove([]string{"uid-a", "1800000000"}, &printed); err != nil {
		t.Fatal(err)
	}
	if _, err := ensurePCKey(); err != nil {
		t.Fatal(err)
	}
	c := config{Relay: s.URL, Group: "uid-a"} // signs with pc.key, read from the disk
	if err := enrollByProof(context.Background(), c, "shop", strings.NewReader(printed.String()), io.Discard); err != nil {
		t.Fatal(err)
	}
	if all, err := loadMachines(); err != nil || all["shop"].ID != machineID(machine) || shown.TS != 1800000000 {
		t.Errorf("got %v %v, shown %d", all, err, shown.TS)
	}
	if prove([]string{"a\nb", "1"}, io.Discard) == nil {
		t.Error("signed for something that is not a group")
	}
}

// login takes the ID token only from the page it opened, and logout undoes it but keeps an older token.
func TestLoginAndLogout(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NLINK_CONFIG", dir+"/link.json")
	var idToken, removed string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			removed = r.URL.Query().Get("pc")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var body struct{ IDToken string }
		json.NewDecoder(r.Body).Decode(&body)
		idToken = body.IDToken
		io.WriteString(w, `{"group":"uid-a"}`)
	}))
	defer s.Close()
	old := config{Relay: s.URL, Token: strings.Repeat("t", 32)}
	if err := saveConfig(dir+"/link.json", old); err != nil {
		t.Fatal(err)
	}

	browser := func(page string) error {
		u, _ := url.Parse(page)
		asked, _ := url.ParseQuery(u.Fragment)
		back := "http://127.0.0.1:" + asked.Get("port") + "/callback"
		for _, state := range []string{"", "0123", asked.Get("state")} {
			res, err := http.PostForm(back, url.Values{"state": {state}, "idToken": {"the-token-" + state}})
			if err != nil {
				return err
			}
			res.Body.Close()
			if refused := res.StatusCode == http.StatusForbidden; refused == (state == asked.Get("state")) {
				t.Errorf("state %q: %s", state, res.Status)
			}
		}
		return nil
	}
	if login(context.Background(), "https://another.example", browser, io.Discard) == nil {
		t.Error("moved to another relay, past its token")
	}
	if err := login(context.Background(), "", browser, io.Discard); err != nil {
		t.Fatal(err)
	}
	c, err := loadOwnerConfig()
	if err != nil || c.Group != "uid-a" || c.Token != old.Token || !strings.HasPrefix(idToken, "the-token-") {
		t.Fatalf("got %+v, %v, %q", c, err, idToken)
	}
	key, err := ensurePCKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := logout(context.Background(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if c, err = loadOwnerConfig(); err != nil || c.Group != "" || c.Token != old.Token {
		t.Errorf("after logout: %+v, %v", c, err)
	}
	if again, _ := ensurePCKey(); removed != machineID(key) || again.Equal(key) {
		t.Errorf("removed %q, or the key stayed", removed)
	}
}

func TestOldNameOfTheRelay(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NLINK_CONFIG", dir+"/link.json")
	if err := saveConfig(dir+"/link.json", config{Relay: oldHostedRelay, Group: "uid-a"}); err != nil {
		t.Fatal(err)
	}
	for _, named := range []string{"", oldHostedRelay, hostedRelay + "/"} {
		if c, err := loginConfig(named); err != nil || c.Relay != hostedRelay {
			t.Errorf("login %q: %q, %v", named, c.Relay, err)
		}
	}
	if _, err := loginConfig("https://relay.example.com"); err == nil {
		t.Error("took the computer to another relay")
	}
}
