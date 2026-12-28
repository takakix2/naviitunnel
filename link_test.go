package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// twoEnds stands in for the relay: what goes into one socket comes out of the other. cut closes both as the relay does.
func twoEnds(t *testing.T) (caller, machine *websocket.Conn, cut func(websocket.StatusCode, string), carried func() int) {
	t.Helper()
	var mu sync.Mutex
	var ends []*websocket.Conn
	bytesSeen := 0
	both := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ws.SetReadLimit(-1)
		mu.Lock()
		ends = append(ends, ws)
		me := len(ends) - 1
		if me == 1 {
			close(both)
		}
		mu.Unlock()
		<-both
		peer := ends[1-me]
		for {
			kind, b, err := ws.Read(context.Background())
			if err != nil {
				peer.Close(websocket.StatusNormalClosure, "peer closed")
				return
			}
			if string(b) == "ping" {
				ws.Write(context.Background(), kind, []byte("pong"))
				continue
			}
			if kind == websocket.MessageBinary {
				mu.Lock()
				bytesSeen += len(b)
				mu.Unlock()
			}
			peer.Write(context.Background(), kind, b)
		}
	}))
	t.Cleanup(srv.Close)
	dial := func() *websocket.Conn {
		ws, _, err := websocket.Dial(t.Context(), srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		ws.SetReadLimit(-1)
		t.Cleanup(func() { ws.CloseNow() })
		return ws
	}
	caller, machine = dial(), dial()
	<-both
	cut = func(code websocket.StatusCode, why string) {
		for _, e := range ends {
			go e.Close(code, why)
		}
	}
	return caller, machine, cut, func() int { mu.Lock(); defer mu.Unlock(); return bytesSeen }
}

func ignore(error) {}

// noSTUN keeps the tests on this computer.
func noSTUN(t *testing.T) {
	t.Helper()
	was := stunServer
	stunServer = ""
	t.Cleanup(func() { stunServer = was })
	if len(outwardAddrs()) == 0 {
		t.Skip("this computer has no address but its own")
	}
}

func isDirect(t *testing.T, l *link) {
	t.Helper()
	select {
	case <-l.tried:
	case <-time.After(directTime + time.Second):
		t.Fatal("the attempt does not end")
	}
	if !l.moved.Load() {
		t.Fatal("it stayed on the relay")
	}
}

func TestAConnectionMovesWithoutLosingAByte(t *testing.T) {
	noSTUN(t)
	a, b, _, carried := twoEnds(t)
	caller, machine := newLink(t.Context(), a, true, true, true, ignore), newLink(t.Context(), b, false, true, true, ignore)
	// Both directions are busy before, during and after the move.
	flow := func(from, to *link) chan error {
		done := make(chan error, 1)
		sum := make(chan [32]byte, 1)
		go func() {
			h, p := sha256.New(), make([]byte, 30_000)
			for more := 300; more > 0; {
				rand.Read(p)
				h.Write(p)
				if _, err := from.Write(p); err != nil {
					done <- err
					return
				}
				if caller.moved.Load() && machine.moved.Load() {
					more--
				}
			}
			sum <- [32]byte(h.Sum(nil))
			from.stream.Close()
		}()
		go func() {
			h := sha256.New()
			_, err := io.Copy(h, to)
			if err == nil && [32]byte(h.Sum(nil)) != <-sum {
				err = errors.New("the bytes changed on the way")
			}
			done <- err
		}()
		return done
	}
	up, down := flow(caller, machine), flow(machine, caller)
	for name, done := range map[string]chan error{"up": up, "down": down} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		case <-time.After(directTime + 10*time.Second):
			t.Fatalf("%s: it hangs, or stays on the relay", name)
		}
	}
	if carried() == 0 {
		t.Error("it was not moved in the middle")
	}
}

// reader reads a link to its end, as the program always does: the notes of the other side come that way too.
type reader struct {
	n    atomic.Int64
	done chan error
}

func (r *reader) Write(p []byte) (int, error) { r.n.Add(int64(len(p))); return len(p), nil }

func readAll(l *link) *reader {
	r := &reader{done: make(chan error, 1)}
	go func() { _, err := io.Copy(r, l); r.done <- err }()
	return r
}

type end struct {
	*link
	got *reader
}

// moved is a connection whose both directions are direct, and are being read.
func moved(t *testing.T) (caller, machine end, cut func(websocket.StatusCode, string)) {
	t.Helper()
	noSTUN(t)
	a, b, cut, _ := twoEnds(t)
	l, m := newLink(t.Context(), a, true, true, true, ignore), newLink(t.Context(), b, false, true, true, ignore)
	caller, machine = end{l, readAll(l)}, end{m, readAll(m)}
	for _, way := range [][2]end{{caller, machine}, {machine, caller}} {
		isDirect(t, way[0].link)
		way[0].Write([]byte("x"))
		for until := time.Now().Add(5 * time.Second); way[1].got.n.Load() == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("nothing comes over it")
			}
		}
	}
	return caller, machine, cut
}

func within(t *testing.T, d time.Duration, c chan error) error {
	t.Helper()
	select {
	case err := <-c:
		return err
	case <-time.After(d):
		t.Fatal("it was not cut")
		return nil
	}
}

func TestTheRelayCutsADirectConnection(t *testing.T) {
	caller, machine, cut := moved(t)
	cut(4005, "this computer was removed")
	for _, e := range []end{caller, machine} {
		wantClose(t, within(t, 5*time.Second, e.got.done), 4005)
	}
	if _, err := caller.Write([]byte("still here")); err == nil {
		t.Error("it can still write")
	}
}

func TestTheLastBytesArriveBeforeTheEnd(t *testing.T) {
	caller, machine, _ := moved(t)
	const size = 5 << 20
	go func() {
		machine.Write(make([]byte, size))
		machine.close(true, 30*time.Second)
	}()
	err := within(t, 30*time.Second, caller.got.done)
	if n := caller.got.n.Load() - 1; n != size || err != nil {
		t.Fatalf("got %d of %d, %v", n, size, err)
	}
	caller.close(false, 0)
}

func TestADirectConnectionThatDiesEnds(t *testing.T) {
	was := directConfig.MaxIdleTimeout
	directConfig.MaxIdleTimeout = 2 * time.Second
	t.Cleanup(func() { directConfig.MaxIdleTimeout = was })
	caller, machine, _ := moved(t)
	machine.end.udp.Close() // as if the network were gone
	if err := within(t, 10*time.Second, caller.got.done); err == nil {
		t.Error("the end is taken for the usual one")
	}
}

func TestWithoutADirectWayItStaysOnTheRelay(t *testing.T) {
	for name, spoil := range map[string]func(*offer){
		"nothing answers":         func(o *offer) { o.Addrs = []string{"192.0.2.1:4000"} },
		"no addresses":            func(o *offer) { o.Addrs = nil },
		"not the one it said":     func(o *offer) { o.Print = "00" },
		"addresses that are junk": func(o *offer) { o.Addrs = []string{"x", "127.0.0.1:4000", "[::1]:4000", "224.0.0.1:4000"} },
	} {
		t.Run(name, func(t *testing.T) {
			noSTUN(t)
			a, b, _, _ := twoEnds(t)
			caller := newLink(t.Context(), a, true, true, true, ignore)
			machine := newLink(t.Context(), b, false, false, true, ignore) // makes no attempt of its own
			e, err := newEndpoint(t.Context(), true)
			if err != nil {
				t.Fatal(err)
			}
			defer e.close()
			o := e.mine
			spoil(&o)
			got := make(chan error, 1)
			go func() {
				b := make([]byte, 5)
				_, err := io.ReadFull(machine, b)
				if err == nil && string(b) != "hello" {
					err = errors.New(string(b))
				}
				got <- err
			}()
			theirs := <-machine.offers
			ctx, cancel := context.WithTimeout(t.Context(), directTime)
			defer cancel()
			go e.answer(ctx, theirs, true, func() error { return machine.say(note{Offer: &o}) })
			go io.Copy(io.Discard, caller)
			select {
			case <-caller.tried:
			case <-time.After(directTime + 2*time.Second):
				t.Fatal("the attempt does not end")
			}
			if caller.moved.Load() {
				t.Fatal("it moved")
			}
			caller.Write([]byte("hello"))
			if err := within(t, 5*time.Second, got); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestAGuestSeesNoPrivateAddress(t *testing.T) {
	was := outwardAddrs
	outwardAddrs = func() []netip.Addr {
		return []netip.Addr{netip.MustParseAddr("10.1.2.3"), netip.MustParseAddr("fd00::1"), netip.MustParseAddr("2001:db8::1")}
	}
	server := stunServer
	stunServer = ""
	defer func() { outwardAddrs, stunServer = was, server }()
	for private, want := range map[bool]int{true: 3, false: 1} {
		e, err := newEndpoint(t.Context(), private)
		if err != nil {
			t.Fatal(err)
		}
		e.close()
		if len(e.mine.Addrs) != want {
			t.Errorf("private=%v: told %v", private, e.mine.Addrs)
		}
		if got := e.mine.worthTrying(private); len(got) != want {
			t.Errorf("private=%v: would try %v", private, got)
		}
	}
	from := offer{Addrs: []string{"192.168.1.1:4000", "[fd00::1]:4000", "8.8.8.8:53", "8.8.8.8:4000"}}
	if got := from.worthTrying(false); len(got) != 1 {
		t.Errorf("a guest can have the machine send to %v", got)
	}
}

func TestSTUNAnswer(t *testing.T) {
	id := []byte{0x21, 0x12, 0xa4, 0x42, 0xb7, 0xe7, 0xa7, 0x01, 0xbc, 0x34, 0xd6, 0x86, 0xfa, 0x87, 0xdf, 0xae}
	// From RFC 5769, 2.2: SOFTWARE, then XOR-MAPPED-ADDRESS.
	b := append([]byte{0x01, 0x01, 0x00, 0x1c}, id...)
	b = append(b, 0x80, 0x22, 0x00, 0x0b, 't', 'e', 's', 't', ' ', 'v', 'e', 'c', 't', 'o', 'r', ' ')
	b = append(b, 0x00, 0x20, 0x00, 0x08, 0x00, 0x01, 0xa1, 0x47, 0xe1, 0x12, 0xa6, 0x43)
	if a, ok := readSTUN(b, id); !ok || a.String() != "192.0.2.1:32853" {
		t.Errorf("got %v %v", a, ok)
	}
	for n := range b {
		readSTUN(b[:n], id) // must not panic
	}
	if _, ok := readSTUN(b, make([]byte, 16)); ok {
		t.Error("took the answer to another request")
	}
}
