package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
)

func TestTheRecordIsRheonAndStillReadsOldLines(t *testing.T) {
	dir := t.TempDir()
	old := `{"at":"2026-12-19T10:00:00+09:00","what":"opened","until":"2026-12-19T18:00:00+09:00"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "record.jsonl"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	record(dir, event{What: "login", By: "nlink@desk", Port: "5000"})

	b, err := os.ReadFile(recordPath(dir, time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal(b, &line); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"v": 1.0, "source": "nlink", "type": "session", "event": "login", "by": "nlink@desk", "port": "5000"} {
		if line[k] != want {
			t.Errorf("%s: %v", k, line[k])
		}
	}
	if line["ts"] == nil || line["until"] != nil {
		t.Errorf("got %v", line)
	}
	got := recent(dir, 10)
	if len(got) != 2 || got[0].What != "opened" || got[0].Until.IsZero() || got[0].At.IsZero() || got[1].What != "login" || got[1].At.IsZero() {
		t.Errorf("read back: %+v", got)
	}
}

func TestTheRelayIsRecordedWhenItChanges(t *testing.T) {
	const wait = "wait" // until an outage is longer than a blip
	for name, c := range map[string]struct {
		saw  []string
		want string
	}{
		"a blip is one line":            {[]string{"connected", "disconnected eof", "connected"}, "connected,reconnected eof"},
		"the first reason is kept":      {[]string{"connected", "disconnected eof", "disconnected dns", "connected"}, "connected,reconnected eof"},
		"an outage is two":              {[]string{"connected", "disconnected eof", wait, "disconnected dns", wait, "connected"}, "connected,disconnected eof,connected"},
		"a second outage":               {[]string{"disconnected dns", wait, "connected", "disconnected eof", wait}, "disconnected dns,connected,disconnected eof"},
		"no network yet at boot":        {[]string{"disconnected dns", "connected"}, "connected"},
		"stopped while connected":       {[]string{"connected", "stopped"}, "connected,disconnected nlink was stopped"},
		"stopped during a blip":         {[]string{"connected", "disconnected eof", "stopped"}, "connected,disconnected eof"},
		"stopped during an outage":      {[]string{"connected", "disconnected eof", wait, "stopped"}, "connected,disconnected eof"},
		"sleep is told beside the blip": {[]string{"connected", "slept", "disconnected slept", "connected"}, "connected,slept,reconnected slept"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var got []string
				l := &relayLog{blip: blip, write: func(e event) { got = append(got, strings.TrimSpace(e.What+" "+e.Why)) }}
				for _, saw := range c.saw {
					if saw == wait {
						time.Sleep(2 * blip)
						synctest.Wait()
						continue
					}
					what, why, _ := strings.Cut(saw, " ")
					l.on(what, why)
				}
				if strings.Join(got, ",") != c.want {
					t.Errorf("got %q", got)
				}
			})
		})
	}
}

func TestAnOutageIsRecordedAtTheTimeItBegan(t *testing.T) {
	dir := t.TempDir()
	at := time.Now().Add(-time.Second * 20)
	record(dir, event{At: at, What: "login"})
	if got := recent(dir, 1); len(got) != 1 || !got[0].At.Equal(at.Round(time.Second)) {
		t.Errorf("got %+v", got)
	}
}

func TestTheReasonIsShortAndNamesNoMachine(t *testing.T) {
	const id = "96f9616e93d0"
	dial := func(ctx context.Context, relay string) error {
		_, err := config{Relay: relay}.dial(ctx, "/wait", url.Values{"id": {id}}, false)
		return err
	}
	// A relay that lets the machine in, then ends in the way its path says.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		if r.URL.Path == "/closed" {
			ws.Close(4005, "this computer was removed")
		}
		ws.CloseNow()
	}))
	defer srv.Close()
	read := func(path string) error {
		ws, _, err := websocket.Dial(t.Context(), srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = ws.Read(t.Context())
		return err
	}
	late, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	for _, c := range []struct {
		err  error
		want string
	}{
		{read("/cut"), "the connection was cut without a reason"},
		{read("/closed"), "the relay closed it: this computer was removed (4005)"},
		{dial(t.Context(), "https://relay.invalid"), "the relay's name could not be looked up: "},
		{dial(t.Context(), "http://127.0.0.1:1"), "the relay could not be reached: "},
		{dial(late, srv.URL), "the relay did not answer"},
	} {
		if got := reason(c.err); !strings.HasPrefix(got, c.want) || strings.Contains(got, id) {
			t.Errorf("%v\n  became %q, want %q", c.err, got, c.want)
		}
	}
}

func TestWhenSSHDIsGoneTheConnectionIsNotBlamed(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	sshd, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	sshd.Close()
	if why := toSSHD(sshd, struct{ io.Reader }{strings.NewReader("x")}); why != "" {
		t.Errorf("got %q", why)
	}
}

func TestALogoutSaysWhenItWasTheConnection(t *testing.T) {
	bytes := func(ws *websocket.Conn) { ws.Write(t.Context(), websocket.MessageBinary, []byte("x")) }
	for name, c := range map[string]struct {
		relay func(ws *websocket.Conn)
		sshd  func(c net.Conn)
		want  string
	}{
		"cut": {func(ws *websocket.Conn) { bytes(ws); ws.CloseNow() }, func(c net.Conn) { io.Copy(io.Discard, c) },
			"the connection was cut without a reason"},
		"this computer was removed": {func(ws *websocket.Conn) { ws.Close(4005, "this computer was removed") }, func(c net.Conn) { io.Copy(io.Discard, c) },
			"the relay closed it: this computer was removed (4005)"},
		"the caller left":  {func(ws *websocket.Conn) { bytes(ws); ws.Close(websocket.StatusNormalClosure, "") }, func(c net.Conn) { io.Copy(io.Discard, c) }, ""},
		"sshd ended first": {func(ws *websocket.Conn) { ws.Read(t.Context()) }, func(c net.Conn) {}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if ws, err := websocket.Accept(w, r, nil); err == nil {
					c.relay(ws)
				}
			}))
			defer srv.Close()
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			go func() {
				if conn, err := l.Accept(); err == nil {
					c.sshd(conn)
					conn.Close()
				}
			}()
			got := []string{}
			defer func(was func(string, string)) { onLogout = was }(onLogout)
			onLogout = func(port, why string) { got = append(got, why) }
			handle(t.Context(), config{Relay: srv.URL}, "id", opening{Open: "conn"}, l.Addr().String())
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestARefusedLoginIsRecordedAndALookIsNot(t *testing.T) {
	dir := t.TempDir()
	w := &loginWatcher{dir: dir, out: io.Discard}
	io.WriteString(w, "Connection closed by authenticating user admin 127.0.0.1 port 61038 [preauth]\n"+
		"Invalid user nobody from 127.0.0.1 port 61039\n"+
		"Connection closed by invalid user nobody 127.0.0.1 port 61039 [preauth]\n"+
		"Connection closed by 127.0.0.1 port 61040 [preauth]\n")
	got := recent(dir, 9)
	if len(got) != 2 || got[0].What != "refused" || got[0].By != "admin" || got[1].By != "nobody" {
		t.Errorf("got %+v", got)
	}
}

func TestTheRecordIsAMonthAFileAndKeptNinetyDays(t *testing.T) {
	dir := t.TempDir()
	for name, age := range map[string]int{"record.jsonl": 100, "record-2000-01.jsonl": 91, "record-2000-02.jsonl": 89} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().AddDate(0, 0, -age)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	record(dir, event{What: "connected"}) // the month's first line clears out
	left, _ := filepath.Glob(filepath.Join(dir, "*"))
	want := []string{filepath.Join(dir, "record-2000-02.jsonl"), recordPath(dir, time.Now())}
	if !slices.Equal(left, want) {
		t.Errorf("left %v", left)
	}
	if len(recent(dir, 9)) != 0 {
		t.Error("the relay's coming and going is listed as someone coming in")
	}
}

func TestOurOwnProbeIsNotSomebodyRefused(t *testing.T) {
	dir := t.TempDir()
	if err := writePrivate(probePath(dir), []byte("42640")); err != nil {
		t.Fatal(err)
	}
	w := &loginWatcher{dir: dir, out: io.Discard}
	io.WriteString(w, "Connection closed by authenticating user admin 127.0.0.1 port 42640 [preauth]\n"+
		"Connection closed by authenticating user admin 127.0.0.1 port 42641 [preauth]\n")
	if got := recent(dir, 9); len(got) != 1 || got[0].Port != "42641" {
		t.Errorf("got %+v", got)
	}
}

func TestALoginTellsThatItIsDirect(t *testing.T) {
	dir := t.TempDir()
	for _, e := range []event{
		{What: "direct", Port: "1"}, {What: "login", By: "a", Port: "1"}, {What: "logout", Port: "1"},
		{What: "login", By: "b", Port: "2"}, {What: "direct", Port: "2"},
		{What: "direct", Port: "3"}, {What: "logout", Port: "3"}, // never got in
		{What: "login", By: "c", Port: "3"}, {What: "login", By: "d", Port: "1"},
	} {
		record(dir, e)
	}
	var got []string
	for _, e := range recent(dir, 9) {
		if e.What == "login" {
			got = append(got, strings.Fields(e.String())[3]+fmt.Sprint(e.Direct))
		}
	}
	if want := []string{"a,true", "b,true", "cfalse", "dfalse"}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}
