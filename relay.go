package main

// This program's side of the relay (relay/worker.ts), for callers and machines alike.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

// dial opens a socket at the relay. Machines are not the owner: they prove themselves on the socket, or by its number.
func (c config) dial(ctx context.Context, path string, q url.Values, asOwner bool) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	h := http.Header{}
	target := c.Relay + path + "?" + q.Encode()
	if asOwner {
		if err := c.authorize(h, http.MethodGet, target); err != nil {
			return nil, err
		}
	}
	ws, res, err := websocket.Dial(ctx, target, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		if res != nil && res.StatusCode == http.StatusUnauthorized {
			return nil, c.unauthorized()
		}
		return nil, fmt.Errorf("cannot reach the relay: %w", err)
	}
	ws.SetReadLimit(-1)
	return ws, nil
}

var errUnauthorized = fmt.Errorf("%w: the relay refused the token; run  nlink setup  again", errNeedsAPerson)

var (
	errReplaced    = fmt.Errorf("%w: another machine is serving with this machine's key (a copied disk?)", errNeedsAPerson)
	errNotEnrolled = errors.New("the relay does not know this machine: run  nlink enroll NAME ID  where you are")
)

// Reasons the relay gives for closing a socket.
const (
	closeReplaced    = 4000
	closeNotWaiting  = 4001
	closeNotEnrolled = 4005
	closeUsedUp      = 4007
)

// dialMachine returns a socket on which the machine has answered; its bytes are those of the machine's sshd.
func (c config) dialMachine(ctx context.Context, name, id string) (*websocket.Conn, error) {
	ws, _, err := c.callMachine(ctx, name, id, false)
	return ws, err
}

// callMachine is dialMachine for a caller that may be able to do without the relay. direct tells whether both are.
func (c config) callMachine(ctx context.Context, name, id string, able bool) (ws *websocket.Conn, direct bool, err error) {
	q := url.Values{"id": {id}}
	if able {
		q.Set("direct", "1")
	}
	ws, err = c.dial(ctx, "/connect", q, true)
	if err != nil {
		return nil, false, err
	}
	readyCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	typ, msg, err := ws.Read(readyCtx)
	cancel()
	var ce websocket.CloseError
	switch {
	case errors.As(err, &ce) && ce.Code == closeNotWaiting:
		err = fmt.Errorf("can't reach %s: it is off, offline, or closed", name)
	case errors.As(err, &ce) && ce.Code == closeNotEnrolled && c.Group == guestGroup:
		err = errInvitationOver
	case errors.As(err, &ce) && ce.Code == closeNotEnrolled:
		err = fmt.Errorf("%s is no longer enrolled at the relay", name)
	case errors.Is(err, context.DeadlineExceeded):
		err = fmt.Errorf("%s did not answer in 15s", name)
	case err != nil:
		err = fmt.Errorf("relay: %w", err)
	case typ == websocket.MessageText && string(msg) == "ready direct":
		direct = true
	case typ != websocket.MessageText || string(msg) != "ready":
		err = errors.New("relay: unexpected reply")
	}
	if err != nil {
		ws.CloseNow()
		return nil, false, err
	}
	return ws, direct, nil
}

var errUsedUp = errors.New("this month's data through the relay is used up, so this connection ended after about 20 MB.\n" +
	"Commands still work, and so does everything that connects directly (as on the same network). It starts anew next month")

// connect passes bytes between ssh and the machine until either ends.
func connect(ctx context.Context, c config, name, id string, in io.Reader, out io.Writer) error {
	ws, direct, err := c.callMachine(ctx, name, id, !directOff())
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	// From here on Ctrl-C is for what runs on the machine, and ssh sends it there. Git's ssh on Windows lets us have it
	// too. We end when ssh does.
	ctx, stop := signal.NotifyContext(context.WithoutCancel(ctx), syscall.SIGTERM)
	defer stop()
	l := newLink(ctx, ws, true, direct, c.Group != guestGroup, func(error) {}) // it works either way: nobody is to be bothered
	sent, got := make(chan error, 1), make(chan error, 1)
	go func() { _, err := io.Copy(l, in); sent <- err }()
	go func() { _, err := io.Copy(out, l); got <- err }()
	select {
	case err = <-sent:
		if err != nil {
			select { // reading tells why, where writing only fails
			case why := <-got:
				if why != nil {
					err = why
				}
			case <-time.After(2 * time.Second):
			}
		}
		l.close(err == nil, 2*time.Second)
	case err = <-got:
		l.close(false, 0)
	}
	if websocket.CloseStatus(err) == closeUsedUp {
		return errUsedUp
	}
	return err
}

// setEnrolled tells the relay whether the machine may wait there.
func (c config) setEnrolled(ctx context.Context, id string, yes bool) error {
	method := http.MethodDelete
	if yes {
		method = http.MethodPut
	}
	return c.machineRequest(ctx, method, url.Values{"id": {id}}, nil)
}

// admit is setEnrolled after a login: the relay takes the machine into the group only with the machine's proof.
func (c config) admit(ctx context.Context, name, id string, proof *ownProof) error {
	b, err := json.Marshal(proof)
	if err != nil {
		return err
	}
	return c.machineRequest(ctx, http.MethodPut, url.Values{"id": {id}, "name": {name}}, b)
}

func (c config) machineRequest(ctx context.Context, method string, q url.Values, body []byte) error {
	res, b, err := c.send(ctx, method, "/machine?"+q.Encode(), body)
	if err != nil {
		return err
	}
	switch res.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusUnauthorized:
		return c.unauthorized()
	case http.StatusForbidden:
		if string(b) == "not your machine" {
			return errNotYours
		}
		return fmt.Errorf("relay: %s", b)
	}
	return fmt.Errorf("relay: %s", res.Status)
}

// send makes one request as this computer, and returns the answer with its body read.
func (c config) send(ctx context.Context, method, path string, body []byte) (*http.Response, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.Relay+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	if err := c.authorize(req.Header, method, req.URL.String()); err != nil {
		return nil, nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot reach the relay: %w", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res, b, err
}

// call makes one signed request about the account, and reads its JSON answer into out.
func (c config) call(ctx context.Context, method, path string, body []byte, out any) error {
	res, b, err := c.send(ctx, method, path, body)
	switch {
	case err != nil:
		return err
	case res.StatusCode == http.StatusUnauthorized && strings.TrimSpace(string(b)) == "unauthorized":
		return errUnknownComputer
	case res.StatusCode/100 != 2:
		return fmt.Errorf("relay: %w (%s)", errors.New(strings.TrimSpace(string(b))), res.Status)
	case out == nil:
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return errors.New("relay: unexpected reply")
	}
	return nil
}

var errUnknownComputer = fmt.Errorf("%w: the relay does not accept this computer (is its clock right?); log in again", errNeedsAPerson)

var errNotYours = errors.New("that machine is no longer yours")

var b64 = base64.StdEncoding.EncodeToString

func relayHost(relay string) (string, error) {
	u, err := url.Parse(relay)
	if err != nil {
		return "", err
	}
	return strings.ToLower(u.Hostname()), nil
}

// authorize says who is asking. A signature is good for this relay, this method and this path, for a few minutes.
func (c config) authorize(h http.Header, method, target string) error {
	if c.Group == "" {
		h.Set("Authorization", "Bearer "+c.Token)
		return nil
	}
	u, err := url.Parse(target)
	if err != nil {
		return err
	}
	key := c.key
	if key == nil {
		path, err := pcKeyPath()
		if err != nil {
			return err
		}
		if key, err = readKey(path); err != nil {
			return errUnknownComputer
		}
	}
	path := u.EscapedPath()
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	ts := time.Now().Unix()
	signed := fmt.Sprintf("naviilink request v1\n%s\n%s\n%s\n%s\n%d",
		strings.ToLower(u.Hostname()), method, path, c.Group, ts)
	h.Set("Authorization", fmt.Sprintf("Link %s %s %d %s",
		c.Group, b64(key.Public().(ed25519.PublicKey)), ts, b64(ed25519.Sign(key, []byte(signed)))))
	return nil
}

// unauthorized says what to do when the relay did not take what authorize sent.
func (c config) unauthorized() error {
	if c.Group != "" {
		return errUnknownComputer
	}
	return errUnauthorized
}

// connectCommand is what ssh runs to get to a machine.
func connectCommand(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	all, err := loadMachines()
	if err != nil {
		return err
	}
	m, ok := all[args[0]]
	if !ok {
		return fmt.Errorf("no machine is called %s: see  nlink list", args[0])
	}
	var c config
	if m.Guest != nil {
		c = m.Guest.config()
	} else if c, err = loadOwnerConfig(); err != nil {
		return err
	}
	return connect(ctx, c, args[0], m.ID, os.Stdin, os.Stdout)
}
