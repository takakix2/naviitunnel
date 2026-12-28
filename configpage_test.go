package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// testPage serves a page, and returns what its browser does: post to it, and get the status and the answer.
func testPage(t *testing.T) (*page, func(path string, in any) (int, map[string]any)) {
	t.Helper()
	s := httptest.NewUnstartedServer(nil)
	ctx, cancel := context.WithCancel(context.Background())
	p := newPage(ctx, "http://"+s.Listener.Addr().String())
	s.Config.Handler = p
	s.Start()
	t.Cleanup(func() { cancel(); s.Close() })
	return p, func(path string, in any) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(in)
		code, out := pagePost(t, p.origin+path, b, http.Header{"Origin": {p.origin}, keyHeader: {p.key}}, "")
		var got map[string]any
		json.Unmarshal(out, &got)
		return code, got
	}
}

func pagePost(t *testing.T, url string, body []byte, h http.Header, host string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header, req.Host = h, host
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestPageIsForOneBrowser(t *testing.T) {
	tempHome(t)
	p, _ := testPage(t)
	open, _ := json.Marshal(map[string]string{"once": p.once})
	from := func(origin, key string) http.Header {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		if key != "" {
			h.Set(keyHeader, key)
		}
		return h
	}
	port := p.origin[strings.LastIndex(p.origin, ":"):]
	for _, c := range []struct {
		what, path, host string
		h                http.Header
		body             []byte
		want             int
	}{
		{"a wrong word", "/api/open", "", from(p.origin, ""), []byte(`{"once":"0123"}`), 403},
		{"another site's page", "/api/open", "", from("https://example.com", ""), open, 403},
		{"no origin", "/api/open", "", from("", ""), open, 403},
		{"another name for 127.0.0.1", "/api/open", "example.com" + port, from(p.origin, ""), open, 403},
		{"the page", "/api/open", "", from(p.origin, ""), open, 200},
		{"the same word again", "/api/open", "", from(p.origin, ""), open, 403},
		{"the page's key", "/api/state", "", from(p.origin, p.key), nil, 200},
		{"no key", "/api/state", "", from(p.origin, ""), nil, 403},
		{"another site with the key", "/api/state", "", from("https://example.com", p.key), nil, 403},
		{"another name with the key", "/api/state", "example.com" + port, from(p.origin, p.key), nil, 403},
		{"ssh's key for the page", "/api/state", "", from(p.origin, p.askKey), nil, 403},
		{"the page's key for ssh", "/ask", "", from("", p.key), nil, 403},
	} {
		if got, _ := pagePost(t, p.origin+c.path, c.body, c.h, c.host); got != c.want {
			t.Errorf("%s: %d, want %d", c.what, got, c.want)
		}
	}
	for path, want := range map[string]int{"/": 200, "/page.js": 200, "/page.css": 200, "/icon.svg": 200, "/../configpage.go": 404, "/api/state": 404} {
		res, err := http.Get(p.origin + path)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != want || !strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("GET %s: %s", path, res.Status)
		}
		if strings.Contains(string(b), p.key) || strings.Contains(string(b), p.once) {
			t.Errorf("GET %s tells a key", path)
		}
	}
}

func TestPageLogin(t *testing.T) {
	tempHome(t)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			io.WriteString(w, `{"group":"uid-a"}`)
		case "/machines":
			io.WriteString(w, `[{"id":"`+strings.Repeat("a", 64)+`","name":"home"}]`)
		case "/usage":
			io.WriteString(w, `{"used":5,"limit":null}`)
		case "/roster":
			http.NotFound(w, r) // a relay from before there were groups
		}
	}))
	defer relay.Close()
	path, _ := configPath()
	if err := saveConfig(path, config{Relay: relay.URL}); err != nil {
		t.Fatal(err)
	}
	p, post := testPage(t)
	if _, got := post("/api/state", nil); got["loggedIn"] != false || got["hasKey"] != false {
		t.Errorf("before: %v", got)
	}
	post("/api/login", nil) // left without logging in
	_, got := post("/api/login", nil)
	u, err := url.Parse(got["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	asked, _ := url.ParseQuery(u.Fragment)
	stay := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := stay.PostForm("http://127.0.0.1:"+asked.Get("port")+"/callback", url.Values{"state": {asked.Get("state")}, "idToken": {"x"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != p.origin+"/" {
		t.Errorf("sent to %s %q", res.Status, res.Header.Get("Location"))
	}
	if _, got := post("/api/state", nil); got["loggedIn"] != true || got["loginError"] != "" {
		t.Errorf("after: %v", got)
	}
	if code, got := post("/api/account", nil); code != 200 || got["machines"].([]any)[0].(map[string]any)["enter"] != false {
		t.Errorf("account: %d %v", code, got)
	}
	for in, want := range map[string]string{
		`{"host":"-oProxyCommand=x"}`:         "host",
		`{"host":"a b"}`:                      "host",
		`{"host":"a","port":70000}`:           "host",
		`{"host":"a","user":"-l"}`:            "user",
		`{"host":"a","user":"x y"}`:           "user",
		`{"host":"a","name":"list"}`:          "name",
		`{"host":"a","name":"--name=../../"}`: "name",
	} {
		if code, got := post("/api/add", json.RawMessage(in)); code != 400 || got["code"] != want {
			t.Errorf("%s: %d %v", in, code, got)
		}
	}
}

// passwordSSHD takes only the password "right".
func passwordSSHD(t *testing.T) (port int, print string) {
	t.Helper()
	host, err := ssh.NewSignerFromKey(testKey(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
		if string(pass) != "right" {
			return nil, no
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				n, ok := <-chans
				if !ok {
					return
				}
				ch, _, err := n.Accept()
				if err == nil {
					io.WriteString(ch, "in\n")
					ch.CloseWrite()
					ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
					ch.Close()
				}
				conn.Wait()
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, ssh.FingerprintSHA256(host.PublicKey())
}

// The real ssh asks on the page about a host it does not know, and for the password until it is right.
func TestRealSSHAsksOnThePage(t *testing.T) {
	for _, program := range sshPrograms() {
		version, err := exec.Command(program, "-V").CombinedOutput()
		if err != nil || !asksElsewhere(string(version)) {
			t.Logf("not with %s: %s", program, version)
			continue
		}
		t.Run(program, func(t *testing.T) {
			dir := t.TempDir()
			port, print := passwordSSHD(t)
			t.Setenv("TEST_SSHD", "-")
			p, post := testPage(t)
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			run := func(answers ...string) (string, []question) {
				ctx, stop := context.WithTimeout(p.ctx, 30*time.Second)
				defer stop()
				p.mu.Lock()
				p.job = &pageJob{ctx: ctx, stop: stop, asked: map[string]bool{}}
				p.mu.Unlock()
				cmd := exec.CommandContext(ctx, program, "-F", "none", "-T", "-p", strconv.Itoa(port),
					"-o", "UserKnownHostsFile="+sshPath(dir+"/known"), "-o", "GlobalKnownHostsFile="+sshPath(dir+"/none"),
					"-o", "PubkeyAuthentication=no", "admin@127.0.0.1", "true")
				cmd.Env = append(os.Environ(), p.askEnv(self)...)
				ended := make(chan string, 1)
				go func() { out, _ := cmd.CombinedOutput(); ended <- string(out) }()
				var asked []question
				for {
					select {
					case out := <-ended:
						return out, asked
					case <-time.After(20 * time.Millisecond):
					}
					_, got := post("/api/state", nil)
					q, ok := got["job"].(map[string]any)["question"].(map[string]any)
					if !ok {
						continue
					}
					text, _ := q["fingerprint"].(string)
					asked = append(asked, question{Kind: q["kind"].(string), Fingerprint: text, Again: q["again"].(bool)})
					if len(asked) > len(answers) {
						post("/api/stop", nil)
						continue
					}
					post("/api/answer", map[string]any{"id": q["id"], "answer": answers[len(asked)-1]})
				}
			}
			if out, _ := run(); strings.Contains(out, "in\n") {
				t.Errorf("stopped at the host key, and got %q", out)
			}
			out, asked := run("yes", "wrong", "right")
			if !strings.Contains(out, "in\n") || len(asked) != 3 {
				t.Fatalf("%q after %+v", out, asked)
			}
			if asked[0].Kind != "host" || asked[0].Fingerprint != print || asked[1].Kind != "secret" || asked[1].Again || !asked[2].Again {
				t.Errorf("asked %+v; the key is %s", asked, print)
			}
		})
	}
}

func TestPageEnds(t *testing.T) {
	p := newPage(context.Background(), "")
	p.seen = time.Now().Add(-pageUnopened - time.Second)
	_, busy := context.WithCancel(context.Background())
	p.loginStop = busy
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	p.waitUntilClosed(ctx, 10*time.Millisecond)
	if ctx.Err() == nil {
		t.Error("ended during a login")
	}
	p.loginStop = nil
	ended := make(chan bool)
	go func() { p.waitUntilClosed(context.Background(), 10*time.Millisecond); close(ended) }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("goes on though nobody opened it")
	}
}

func TestAsksElsewhere(t *testing.T) {
	for version, want := range map[string]bool{
		"OpenSSH_for_Windows_8.1p1, LibreSSL 3.0.2": false, "OpenSSH_for_Windows_9.5p2, LibreSSL 3.8.2": true,
		"OpenSSH_8.3p1": false, "OpenSSH_8.4p1 Debian": true, "OpenSSH_10.3p1": true, "dropbear": false,
	} {
		if asksElsewhere(version) != want {
			t.Errorf("%s: want %v", version, want)
		}
	}
}
