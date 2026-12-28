package main

// The login path. A login registers this computer's key at the relay, once. From then on each
// request is signed with that key; nothing else of the login is kept. A relay of one's own takes a token instead.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

var validGroup = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// The hosted relay, for a login that names none.
const hostedRelay = "https://tunnel.navii.online"

// Its first name, which goes on working. A config with it means the same relay.
const oldHostedRelay = "https://link.navii.online"

const loginWait = 5 * time.Minute

// loginConfig is the config a login starts from. It does not take a computer from one relay to another: the token
// kept for the old one, or a machine waiting there, would be lost.
func loginConfig(relay string) (config, error) {
	c, err := loadConfig()
	switch {
	case errors.Is(err, errNotSetUp):
		c = config{}
	case err != nil:
		return c, err
	case relay == "":
		relay = c.Relay
	}
	if relay == "" {
		relay = hostedRelay
	}
	if relay, err = checkRelayURL(relay); err != nil {
		return c, err
	}
	if c.Relay != "" && c.Relay != relay {
		path, _ := configPath()
		return c, fmt.Errorf("this computer uses the relay %s; to log in to %s, move %s away first", c.Relay, relay, path)
	}
	c.Relay = relay
	return c, nil
}

// pcName is what this computer is called in the account's list.
func pcName() string {
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(strings.ToLower(host), ".")
	if checkName(host) != nil {
		return "pc"
	}
	return host
}

func login(ctx context.Context, relay string, open func(string) error, say io.Writer) error {
	return loginFrom(ctx, relay, "", open, say)
}

// loginFrom is login for a page of ours, to which the browser goes back afterwards.
func loginFrom(ctx context.Context, relay, back string, open func(string) error, say io.Writer) error {
	c, err := loginConfig(relay)
	if err != nil {
		return err
	}
	if c.Group != "" {
		return errors.New("this computer is logged in already; nlink logout  first")
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	key, err := ensurePCKey()
	if err != nil {
		return err
	}
	err = askBrowser(ctx, c.Relay, "", back, open, say, func(ctx context.Context, idToken string) error {
		logged, err := register(ctx, c, key, idToken)
		if err != nil {
			return err
		}
		logged.Token = c.Token // kept for logout
		return saveConfig(path, logged)
	})
	if err == nil {
		fmt.Fprintln(say, "Logged in.")
	}
	return err
}

// askBrowser opens the relay's login page, waits on 127.0.0.1 for the ID token it sends back, and hands it to use.
// The browser is then sent to back, if that is given.
func askBrowser(ctx context.Context, relay, purpose, back string, open func(string) error, say io.Writer, use func(context.Context, string) error) error {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	state := hex.EncodeToString(random)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, loginWait)
	defer cancel()

	done := make(chan error, 1)
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("POST /callback", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		idToken := r.PostFormValue("idToken")
		if subtle.ConstantTimeCompare([]byte(r.PostFormValue("state")), []byte(state)) != 1 || idToken == "" {
			http.Error(w, "this is not the login that was started here", http.StatusForbidden)
			return
		}
		once.Do(func() {
			err := use(ctx, idToken)
			if back != "" {
				http.Redirect(w, r, back, http.StatusSeeOther)
				done <- err
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			if err != nil {
				fmt.Fprintf(inLanguage(w, r), "It did not work: %v\n", err)
			} else {
				fmt.Fprintln(inLanguage(w, r), "Done. You can close this page.")
			}
			done <- err
		})
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(listener)
	defer func() { // let the page get its answer
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		server.Shutdown(shutCtx)
	}()

	page := fmt.Sprintf("%s/login#port=%d&state=%s", relay, listener.Addr().(*net.TCPAddr).Port, state)
	if purpose != "" {
		page += "&for=" + purpose
	}
	fmt.Fprintf(say, "Log in with Google or Apple in the browser of this computer:\n\n  %s\n\n", page)
	if err := open(page); err != nil {
		fmt.Fprintf(say, "(could not open a browser: %v)\n", err)
	}
	select {
	case err = <-done:
	case <-ctx.Done():
		err = errors.New("no login arrived; try again")
	}
	return err
}

// inLanguage is w for a page in the language of the browser that asked.
func inLanguage(w http.ResponseWriter, r *http.Request) io.Writer {
	if isJapanese(r.Header.Get("Accept-Language")) {
		return inJapanese{w}
	}
	return w
}

// logout removes this computer's key from the account. A token saved before the login is in use again.
func logout(ctx context.Context, say io.Writer) error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	if c.Group == "" {
		return errors.New("this computer is not logged in")
	}
	key, err := ensurePCKey()
	if err != nil {
		return err
	}
	c.key = key
	g, err := holdGroup(c)
	if err != nil {
		return err
	}
	if g.held.Root != "" {
		if err := g.sync(ctx); err != nil && !errors.Is(err, errUnknownComputer) {
			return err
		}
		if err := g.logOut(ctx); err != nil && !errors.Is(err, errUnknownComputer) {
			return err
		}
	}
	// A key the relay already refuses is out of the account; only this side is left to clean.
	gone := "/pc?pc=" + idOf(key.Public().(ed25519.PublicKey))
	if err := c.call(ctx, http.MethodDelete, gone, nil, nil); err != nil && !errors.Is(err, errUnknownComputer) {
		return err
	}
	if err := dropLogin(c); err != nil {
		return err
	}
	fmt.Fprintln(say, "Logged out.")
	return nil
}

// dropLogin takes the login out of this computer's files.
func dropLogin(c config) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	g, err := holdGroup(c)
	if err == nil {
		err = g.drop()
	}
	if err != nil {
		return err
	}
	c.Group = ""
	if err := saveConfig(path, c); err != nil {
		return err
	}
	keyFile, err := pcKeyPath()
	if err != nil {
		return err
	}
	if err := os.Remove(keyFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func openBrowser(url string) error {
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// register shows the relay a fresh login and this computer's key, and returns the config to use from then on.
func register(ctx context.Context, c config, key ed25519.PrivateKey, idToken string) (config, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"idToken": idToken, "key": b64(key.Public().(ed25519.PublicKey)), "name": pcName()})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Relay+"/login", bytes.NewReader(body))
	if err != nil {
		return c, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return c, fmt.Errorf("cannot reach the relay: %w", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return c, err
	}
	if res.StatusCode == http.StatusNotFound {
		return c, errors.New("this relay has no logins: use  nlink setup <relay-url>  and its token")
	}
	if res.StatusCode != http.StatusOK {
		return c, fmt.Errorf("the relay refused the login: %w", errors.New(strings.TrimSpace(string(b))))
	}
	var got struct {
		Group string `json:"group"`
	}
	if err := json.Unmarshal(b, &got); err != nil || !validGroup.MatchString(got.Group) {
		return c, errors.New("relay: unexpected reply")
	}
	return config{Relay: c.Relay, Group: got.Group, key: key}, nil
}
