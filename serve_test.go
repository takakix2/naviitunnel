package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func testKey(t testing.TB) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// accept plays the relay's side of the proof, believing anything.
func accept(ctx context.Context, ws *websocket.Conn) {
	ws.Write(ctx, websocket.MessageText, []byte(`{"challenge":"c"}`))
	ws.Read(ctx)
	ws.Write(ctx, websocket.MessageText, []byte(`{"waiting":true}`))
}

// fakeRelay accepts every control socket and hands it to fn with its number, counting from 1.
func fakeRelay(t *testing.T, fn func(n int32, ws *websocket.Conn)) config {
	t.Helper()
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		fn(n.Add(1), ws)
	}))
	t.Cleanup(s.Close)
	return config{Relay: s.URL, Token: "t"}
}

func TestServeComesBackAfterTheLineDrops(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	back := make(chan struct{})
	c := fakeRelay(t, func(n int32, ws *websocket.Conn) {
		accept(ctx, ws)
		if n == 1 {
			ws.CloseNow() // no close frame, like a network that went away
			return
		}
		close(back)
		<-ctx.Done()
	})
	done := make(chan error, 1)
	key := testKey(t)
	go func() { done <- serve(ctx, c, key, "127.0.0.1:1") }()
	select {
	case <-back:
	case err := <-done:
		t.Fatalf("serve gave up: %v", err)
	case <-ctx.Done():
		t.Fatal("serve did not reconnect")
	}
}

func TestServeStopsWhenAnotherHasItsKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := fakeRelay(t, func(_ int32, ws *websocket.Conn) {
		accept(ctx, ws)
		ws.Close(closeReplaced, "replaced")
	})
	if err := serve(ctx, c, testKey(t), "127.0.0.1:1"); !errors.Is(err, errReplaced) {
		t.Fatalf("got %v", err)
	}
}

func TestServeComesBackWhenItIsEnrolledAgain(t *testing.T) {
	old := notEnrolledDelay
	notEnrolledDelay = 10 * time.Millisecond
	defer func() { notEnrolledDelay = old }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := fakeRelay(t, func(n int32, ws *websocket.Conn) {
		if n < 3 {
			ws.Close(closeNotEnrolled, "this machine is not enrolled")
			return
		}
		accept(ctx, ws)
		cancel()
	})
	if err := serve(ctx, c, testKey(t), "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("it never came back")
	}
}

func TestRelayURLMustBeHTTPS(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://relay.example": true,
		"http://127.0.0.1:8787": true,
		"http://relay.example":  false,
		"relay.example":         false,
	} {
		if _, err := checkRelayURL(url); (err == nil) != ok {
			t.Errorf("%s: err = %v", url, err)
		}
	}
}
