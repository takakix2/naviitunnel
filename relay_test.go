package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// These run against the real Worker (relay/worker.ts).

func realRelay(t *testing.T) (context.Context, config) {
	t.Helper()
	c := config{Relay: os.Getenv("NLINK_TEST_RELAY"), Token: os.Getenv("NLINK_TEST_TOKEN")}
	if c.Relay == "" {
		t.Skip("NLINK_TEST_RELAY is not set")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	// With an ID token the same tests run on the login path: relay/test/go.mjs.
	if idToken := os.Getenv("NLINK_TEST_ID_TOKEN"); idToken != "" {
		var err error
		if c, err = register(ctx, c, testKey(t), idToken); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, c
}

// echo stands in for sshd.
func echo(t *testing.T) string {
	t.Helper()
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
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return l.Addr().String()
}

func enrolled(t *testing.T, ctx context.Context, c config) (ed25519.PrivateKey, string) {
	t.Helper()
	key := testKey(t)
	id := machineID(key)
	var err error
	if c.Group != "" {
		var proof *ownProof
		if proof, err = proveOwner(key, c.Relay, c.Group, time.Now().Unix()); err == nil {
			err = c.admit(ctx, "box", id, proof)
		}
	} else {
		err = c.setEnrolled(ctx, id, true)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.setEnrolled(context.Background(), id, false) })
	return key, id
}

// machineOf is the config a machine has: no token.
func machineOf(c config) config { return config{Relay: c.Relay} }

// roundTrip sends n random bytes through the relay and wants them back.
func roundTrip(ctx context.Context, c config, id string, n int) error {
	sent := make([]byte, n)
	rand.Read(sent)
	in, feed := io.Pipe()
	back, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := connect(ctx, c, "box", id, in, out)
		out.CloseWithError(errors.Join(io.EOF, err))
		done <- err
	}()
	go feed.Write(sent)
	got := make([]byte, n)
	if _, err := io.ReadFull(back, got); err != nil {
		return err
	}
	if !bytes.Equal(sent, got) {
		return errors.New("the bytes changed on the way")
	}
	feed.Close()
	return <-done
}

// untilReachable waits for serve to be waiting.
func untilReachable(t *testing.T, ctx context.Context, c config, id string) {
	t.Helper()
	var err error
	for ctx.Err() == nil {
		if err = roundTrip(ctx, c, id, 10); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("never reachable: %v", err)
}

func wantClose(t *testing.T, err error, code websocket.StatusCode) {
	t.Helper()
	if websocket.CloseStatus(err) != code {
		t.Fatalf("want close %d, got %v", code, err)
	}
}

func TestRelayCarriesBytes(t *testing.T) {
	ctx, c := realRelay(t)
	key, id := enrolled(t, ctx, c)
	go serve(ctx, machineOf(c), key, echo(t))
	untilReachable(t, ctx, c, id)
	if err := roundTrip(ctx, c, id, 1<<20); err != nil {
		t.Fatal(err)
	}
}

func TestRelayRefusesAMachineNobodyEnrolled(t *testing.T) {
	ctx, c := realRelay(t)
	wantClose(t, waitOnce(ctx, machineOf(c), testKey(t), "127.0.0.1:1"), closeNotEnrolled)
}

func TestOnlyTheKeyCanWait(t *testing.T) {
	ctx, c := realRelay(t)
	key, id := enrolled(t, ctx, c)
	go serve(ctx, machineOf(c), key, echo(t))
	untilReachable(t, ctx, c, id)

	for name, tryWith := range map[string]struct {
		key   ed25519.PrivateKey
		relay string
	}{
		"another machine's key":      {testKey(t), c.Relay},
		"an answer to another relay": {key, "https://relay.example"},
	} {
		ws, err := machineOf(c).dial(ctx, "/wait", url.Values{"id": {id}}, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := proveWaiting(ctx, ws, tryWith.relay, tryWith.key); websocket.CloseStatus(err) != 4006 {
			t.Errorf("%s: got %v", name, err)
		}
		ws.CloseNow()
	}
	// A socket that has proved nothing is neither handed callers nor replaces the one that has.
	ws, err := machineOf(c).dial(ctx, "/wait", url.Values{"id": {id}}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if err := roundTrip(ctx, c, id, 1000); err != nil {
		t.Fatalf("the real machine was disturbed: %v", err)
	}
}

func TestTheSameKeyReplaces(t *testing.T) {
	ctx, c := realRelay(t)
	key, id := enrolled(t, ctx, c)
	first := make(chan error, 1)
	to := echo(t)
	go func() { first <- serve(ctx, machineOf(c), key, to) }()
	untilReachable(t, ctx, c, id)
	go serve(ctx, machineOf(c), key, to)
	select {
	case err := <-first:
		if !errors.Is(err, errReplaced) {
			t.Fatalf("got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("two machines wait with one key")
	}
	untilReachable(t, ctx, c, id)
}

func TestForgettingCutsEverything(t *testing.T) {
	ctx, c := realRelay(t)
	key, id := enrolled(t, ctx, c)
	to := echo(t)
	waiting := make(chan error, 1)
	go func() { waiting <- waitOnce(ctx, machineOf(c), key, to) }()
	untilReachable(t, ctx, c, id)

	in, feed := io.Pipe()
	defer feed.Close()
	back, out := io.Pipe()
	open := make(chan error, 1)
	go func() { open <- connect(ctx, c, "box", id, in, out) }()
	go feed.Write([]byte("x"))
	if _, err := io.ReadFull(back, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if err := c.setEnrolled(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	for name, ch := range map[string]chan error{"the waiting machine": waiting, "an open connection": open} {
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Errorf("%s was not cut", name)
		}
	}
	wantClose(t, waitOnce(ctx, machineOf(c), key, to), closeNotEnrolled)
}

func TestOnlyTheOwnerEnrollsAndConnects(t *testing.T) {
	ctx, c := realRelay(t)
	key, id := enrolled(t, ctx, c)
	go serve(ctx, machineOf(c), key, echo(t))
	untilReachable(t, ctx, c, id)
	for _, token := range []string{"", "x", c.Token + "x"} {
		bad := config{Relay: c.Relay, Token: token}
		if err := bad.setEnrolled(ctx, machineID(testKey(t)), true); !errors.Is(err, errUnauthorized) {
			t.Errorf("enroll: %v", err)
		}
		if err := bad.setEnrolled(ctx, id, false); !errors.Is(err, errUnauthorized) {
			t.Errorf("forget: %v", err)
		}
		if err := roundTrip(ctx, bad, id, 1); !errors.Is(err, errUnauthorized) {
			t.Errorf("connect: %v", err)
		}
	}
}

// The machine's side of a connection needs no token, so its number has to be one the relay gave out.
func TestDataNeedsARealConnection(t *testing.T) {
	ctx, c := realRelay(t)
	_, id := enrolled(t, ctx, c)
	for _, conn := range []string{"", "11111111-1111-4111-8111-111111111111"} {
		ws, err := machineOf(c).dial(ctx, "/data", url.Values{"id": {id}, "conn": {conn}}, false)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = ws.Read(ctx)
		wantClose(t, err, 4003)
	}
}

func TestProofIsNotTakenAsText(t *testing.T) {
	ctx, c := realRelay(t)
	_, id := enrolled(t, ctx, c)
	for _, msg := range []string{"", "null", `{}`, `{"key":"!","sig":"!"}`, `{"waiting":true}`} {
		ws, err := machineOf(c).dial(ctx, "/wait", url.Values{"id": {id}}, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, b, err := ws.Read(ctx); err != nil || !json.Valid(b) {
			t.Fatalf("no challenge: %s %v", b, err)
		}
		ws.Write(ctx, websocket.MessageText, []byte(msg))
		_, _, err = ws.Read(ctx)
		wantClose(t, err, 4006)
	}
}

func TestForgettingCutsADirectConnection(t *testing.T) {
	ctx, c := realRelay(t)
	key, id := enrolled(t, ctx, c)
	go serve(ctx, machineOf(c), key, echo(t))
	untilReachable(t, ctx, c, id)
	ws, direct, err := c.callMachine(ctx, "box", id, true)
	if err != nil || !direct {
		t.Fatal(direct, err)
	}
	l := newLink(ctx, ws, true, direct, true, ignore)
	got := readAll(l)
	isDirect(t, l)
	l.Write([]byte("x"))
	for got.n.Load() == 0 && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	if l.in == nil {
		t.Fatal("the answer did not come over the direct connection")
	}
	if err := c.setEnrolled(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	wantClose(t, within(t, 5*time.Second, got.done), closeNotEnrolled)
}

func TestACallerThatIsNotAbleStaysOnTheRelay(t *testing.T) {
	ctx, c := realRelay(t)
	key, id := enrolled(t, ctx, c)
	go serve(ctx, machineOf(c), key, echo(t))
	untilReachable(t, ctx, c, id)
	ws, direct, err := c.callMachine(ctx, "box", id, false)
	if err != nil || direct {
		t.Fatal(direct, err)
	}
	ws.CloseNow()
}

func TestItCanBeTurnedOff(t *testing.T) {
	t.Setenv("NLINK_DIRECT", "off")
	if !directOff() {
		t.Error("NLINK_DIRECT=off does nothing")
	}
}

// endless is an upload that does not stop by itself.
type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }

func TestWhenTheMonthIsUsedUpTheCallerIsToldWhy(t *testing.T) {
	t.Setenv("NLINK_DIRECT", "off")
	silent, w := io.Pipe()
	defer w.Close()
	for what, in := range map[string]io.Reader{"sending": endless{}, "receiving": silent} {
		c := fakeRelay(t, func(_ int32, ws *websocket.Conn) {
			ws.Write(t.Context(), websocket.MessageText, []byte("ready"))
			ws.Write(t.Context(), websocket.MessageBinary, []byte("some"))
			ws.Close(closeUsedUp, "used up")
		})
		var out bytes.Buffer
		if err := connect(t.Context(), c, "box", "id", in, &out); err != errUsedUp || out.String() != "some" {
			t.Errorf("%s: got %v after %q", what, err, out.String())
		}
	}
}
