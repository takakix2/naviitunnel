package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestShowUsage(t *testing.T) {
	t.Setenv("NLINK_CONFIG", t.TempDir()+"/link.json")
	if _, err := ensurePCKey(); err != nil {
		t.Fatal(err)
	}
	reply := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "GET /usage" {
			t.Errorf("asked for %s %s", r.Method, r.URL.Path)
		}
		io.WriteString(w, reply)
	}))
	defer s.Close()
	december := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	anew := "; it starts anew at " + shown(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) + "\n"
	const direct = "What connects directly does not count\n"
	for _, c := range []struct{ reply, want string }{
		{`{"used":0,"limit":100000000000}`, "0.0 MB of 100.0 GB through the relay this month" + anew + direct},
		{`{"used":12345678,"limit":100000000000}`, "12.3 MB of 100.0 GB through the relay this month" + anew + direct},
		{`{"used":100010000000,"limit":100000000000}`, "100.0 GB of 100.0 GB through the relay this month" + anew +
			"That is all of it: until then, a connection through the relay ends after about 20 MB\n" + direct},
		{`{"used":5000000000,"limit":null}`, "5.0 GB through the relay this month\n"},
	} {
		reply = c.reply
		var out strings.Builder
		if err := showUsage(context.Background(), config{Relay: s.URL, Group: "uid-a"}, december, &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != c.want {
			t.Errorf("%s:\n%s\nnot\n%s", c.reply, out.String(), c.want)
		}
	}
}

func TestAccountCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NLINK_CONFIG", dir+"/link.json")
	key, err := ensurePCKey()
	if err != nil {
		t.Fatal(err)
	}
	self, other := machineID(key), strings.Repeat("b", 64)
	mine, theirs := strings.Repeat("c", 64), strings.Repeat("d", 64)
	var did []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		did = append(did, r.Method+" "+r.URL.RequestURI())
		switch r.URL.Path {
		case "/pcs":
			json.NewEncoder(w).Encode([]listed{{ID: self, Name: "desk"}, {ID: other, Name: "laptop"}})
		case "/machines":
			json.NewEncoder(w).Encode([]listed{{ID: mine, Name: "shop"}, {ID: theirs, Name: "office"}})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer s.Close()
	c := config{Relay: s.URL, Group: "uid-a"}
	if err := saveConfig(dir+"/link.json", c); err != nil {
		t.Fatal(err)
	}
	if err := saveMachines(map[string]machine{"store": {ID: mine, User: "admin", HostKey: testPub(t)}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	var out strings.Builder
	if err := list(ctx, &out); err != nil {
		t.Fatal(err)
	}
	want := "office  (not from this computer: add it on its network first)\nstore  (in your account: shop)\n"
	if out.String() != want {
		t.Errorf("list: %q", out.String())
	}
	if forgetPC(ctx, c, "desk", io.Discard) == nil || forgetPC(ctx, c, "nobody", io.Discard) == nil {
		t.Error("forgot itself, or a computer that is not there")
	}
	did = nil
	if err := forgetPC(ctx, c, "laptop", io.Discard); err != nil || did[len(did)-1] != "DELETE /pc?pc="+other {
		t.Errorf("forget: %v, %v", err, did)
	}

	did = nil
	browser := func(page string) error {
		u, _ := url.Parse(page)
		asked, _ := url.ParseQuery(u.Fragment)
		if asked.Get("for") != "delete" {
			t.Errorf("the page was not told what for: %s", u.Fragment)
		}
		res, err := http.PostForm("http://127.0.0.1:"+asked.Get("port")+"/callback", url.Values{"state": {asked.Get("state")}, "idToken": {"x"}})
		if err == nil {
			res.Body.Close()
		}
		return err
	}
	if deleteAccount(ctx, c, strings.NewReader("no\n"), browser, io.Discard) == nil || len(did) != 0 {
		t.Errorf("deleted without a yes: %v", did)
	}
	if err := deleteAccount(ctx, c, strings.NewReader("delete\n"), browser, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, err := loadConfig(); err != nil || got.Group != "" || len(did) != 1 || did[0] != "DELETE /account" {
		t.Errorf("after: %+v, %v, %v", got, err, did)
	}
}
