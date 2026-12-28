package main

// The machine's side of a connection: it waits at the relay, and hands each caller to sshd.

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// waitForKeyOnlySSHD returns once the sshd at addr has shown it takes no passwords. At boot it may not be up yet.
func waitForKeyOnlySSHD(ctx context.Context, addr string) error {
	for {
		err := refusePasswordSSHD(addr)
		if err == nil || errors.Is(err, errNeedsAPerson) {
			return err
		}
		log.Printf("%v, trying again", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// opening is how the relay tells a machine of a caller.
type opening struct {
	Open   string `json:"open"`   // the connection's number
	Direct bool   `json:"direct"` // the caller can do without the relay
	Guest  bool   `json:"guest"`
	Roster int    `json:"roster"` // in place of a caller: the group's roster has this many entries now
}

// handle joins one caller to sshd until either ends.
func handle(ctx context.Context, c config, id string, call opening, to string) {
	tcp, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", to)
	if err != nil {
		log.Printf("cannot reach %s: %v", to, err)
		return
	}
	defer tcp.Close()
	q := url.Values{"id": {id}, "conn": {call.Open}}
	direct := call.Direct && !directOff()
	if direct {
		q.Set("direct", "1")
	}
	ws, err := c.dial(ctx, "/data", q, false)
	if err != nil {
		log.Print(err)
		return
	}
	defer ws.CloseNow()
	log.Printf("connection open   %s", call.Open)
	_, port, _ := net.SplitHostPort(tcp.LocalAddr().String()) // sshd's name for this connection
	l := newLink(ctx, ws, false, direct, !call.Guest, func(err error) {
		if err != nil {
			log.Printf("connection stays on the relay: %v", err)
			return
		}
		onDirect(port)
	})
	watching, stop := context.WithCancel(ctx)
	defer stop()
	if dir, err := linkDir(); err == nil {
		go cutWhenRemoved(watching, dir, port, func() { tcp.Close() })
	}
	sent, got := make(chan error, 1), make(chan string, 1)
	go func() { _, err := io.Copy(l, tcp); sent <- err }()
	go func() { got <- toSSHD(tcp, l) }()
	why, written := "", false
	select {
	case err := <-sent:
		written = err == nil
	case why = <-got:
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		why = "nlink was stopped"
	}
	onLogout(port, why)
	l.close(written, 30*time.Second)
	log.Printf("connection closed %s", call.Open)
}

// toSSHD copies what the caller sends until that ends. It returns why the caller's side ended, or "" when it was
// closed in the usual way or sshd had gone first.
func toSSHD(sshd io.Writer, caller io.Reader) string {
	// Only as a Writer: a TCPConn that copies by itself names every error its own.
	_, err := io.Copy(struct{ io.Writer }{sshd}, caller)
	var op *net.OpError
	if err == nil || (errors.As(err, &op) && op.Op == "write") { // writing is to sshd, reading is from the relay
		return ""
	}
	return reason(err)
}

// onLogout is told when a caller's connection has ended. serve's command records it, as with onRelay.
var onLogout = func(port, why string) {}

// onDirect is told when a connection has gone over to a direct one.
var onDirect = func(port string) {}

// onRelay is told when the relay comes and goes. serve's command records it; nothing else does.
var onRelay = func(what, why string) {}

// keepAlive pings on the control socket, and closes it when this machine has slept: it may be dead without a sign.
func keepAlive(ctx context.Context, ws *websocket.Conn, slept *atomic.Bool) {
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	clock := time.NewTicker(5 * time.Second)
	defer clock.Stop()
	last := time.Now().Round(0) // wall clock: the monotonic one stands still while the machine sleeps
	for {
		select {
		case <-ctx.Done():
			return
		case <-clock.C:
			now := time.Now().Round(0)
			if now.Sub(last) > 30*time.Second {
				log.Print("the clock jumped (this machine slept); reconnecting")
				onRelay("slept", "")
				slept.Store(true)
				ws.CloseNow()
				return
			}
			last = now
		case <-ping.C:
			if ws.Write(ctx, websocket.MessageText, []byte("ping")) != nil {
				return
			}
		}
	}
}

// waitOnce holds one control socket until it fails.
func waitOnce(ctx context.Context, c config, key ed25519.PrivateKey, to string) error {
	id := machineID(key)
	ws, err := c.dial(ctx, "/wait", url.Values{"id": {id}}, false)
	if err != nil {
		return err
	}
	defer ws.CloseNow()
	if err := proveWaiting(ctx, ws, c.Relay, key); err != nil {
		return err
	}
	log.Printf("waiting, callers go to %s", to)
	onRelay("connected", "")
	ctx2, cancel := context.WithCancel(ctx)
	defer cancel()
	var slept atomic.Bool
	go keepAlive(ctx2, ws, &slept)
	go fetchRoster(ctx2, c, key)
	for {
		// A pong arrives for every ping, so silence this long means the socket is dead (sleep, a changed network).
		rctx, rcancel := context.WithTimeout(ctx2, 70*time.Second)
		_, msg, err := ws.Read(rctx)
		rcancel()
		if slept.Load() {
			return errors.New("this machine slept")
		}
		if err != nil {
			return err
		}
		if string(msg) == "pong" {
			continue
		}
		var m opening
		if json.Unmarshal(msg, &m) != nil {
			continue
		}
		if m.Open != "" {
			go handle(ctx, c, id, m, to)
		}
		if m.Roster > 0 {
			go fetchRoster(ctx2, c, key)
		}
	}
}

// A machine that is not enrolled asks rarely, since it may stay that way.
var notEnrolledDelay = 5 * time.Minute

// serve waits at the relay for as long as ctx lets it. Only what needs a person makes it give up.
func serve(ctx context.Context, c config, key ed25519.PrivateKey, to string) error {
	delay := time.Second
	for {
		start := time.Now()
		err := waitOnce(ctx, c, key, to)
		if ctx.Err() != nil {
			onRelay("stopped", "")
			return nil
		}
		var ce websocket.CloseError
		if errors.As(err, &ce) {
			switch ce.Code {
			case closeReplaced:
				onRelay("disconnected", errReplaced.Error())
				onRelay("stopped", "")
				return errReplaced
			case closeNotEnrolled:
				// Not final: enrolling it again must be enough, with nobody at the machine.
				err, delay = errNotEnrolled, notEnrolledDelay
			}
		}
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		log.Printf("disconnected (%v), retrying in %s", err, delay)
		onRelay("disconnected", reason(err))
		select {
		case <-ctx.Done():
			onRelay("stopped", "")
			return nil
		case <-time.After(delay):
		}
		delay = min(delay*2, 30*time.Second)
	}
}

// proveWaiting answers the relay's challenge on a new control socket, and returns once the relay has accepted it.
func proveWaiting(ctx context.Context, ws *websocket.Conn, relay string, key ed25519.PrivateKey) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	host, err := relayHost(relay)
	if err != nil {
		return err
	}
	var m struct {
		Challenge string `json:"challenge"`
		Waiting   bool   `json:"waiting"`
	}
	read := func() error {
		_, b, err := ws.Read(ctx)
		if err != nil {
			return err
		}
		return json.Unmarshal(b, &m)
	}
	if err := read(); err != nil {
		return err
	}
	if m.Challenge == "" {
		return errors.New("relay: unexpected reply")
	}
	signed := "naviilink wait v1\n" + host + "\n" + m.Challenge
	proof, _ := json.Marshal(map[string]string{
		"key": b64(key.Public().(ed25519.PublicKey)),
		"sig": b64(ed25519.Sign(key, []byte(signed))),
	})
	if err := ws.Write(ctx, websocket.MessageText, proof); err != nil {
		return err
	}
	if err := read(); err != nil {
		return err
	}
	if !m.Waiting {
		return errors.New("relay: unexpected reply")
	}
	return nil
}

func serveCommand(ctx context.Context, args []string) error {
	fs := newFlags("serve")
	to := fs.String("to", "127.0.0.1:22", "the sshd to hand callers to")
	allow := fs.Bool("allow-password", false, "serve even though the sshd accepts passwords")
	if err := fs.Parse(args); err != nil {
		return err
	}
	c, err := loadConfig()
	if err != nil {
		return err
	}
	key, err := loadKey()
	if err != nil {
		return err
	}
	dir, err := linkDir()
	if err != nil {
		return err
	}
	onRelay = (&relayLog{write: func(e event) { record(dir, e) }, blip: blip}).on
	onDirect = func(port string) { record(dir, event{What: "direct", Port: port}) }
	onLogout = func(port, why string) { record(dir, event{What: "logout", Port: port, Why: why}) }
	probing = func(port string) {
		if err := writePrivate(probePath(dir), []byte(port)); err != nil {
			log.Print(err)
		}
	}
	if !*allow {
		if err := waitForKeyOnlySSHD(ctx, *to); err != nil {
			return err
		}
	}
	return serve(ctx, c, key, *to)
}
