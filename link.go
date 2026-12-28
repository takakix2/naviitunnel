package main

// One open connection between a caller and a machine. It starts through the relay, and moves to a direct one if that
// can be had, while it is in use. The sockets at the relay stay open until the end: closing them is how the relay cuts
// off whoever may no longer be in.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/quic-go/quic-go"
)

// note is what the two sides say to each other in text; the bytes of the connection are binary.
type note struct {
	Offer *offer `json:"offer,omitempty"`
	// What follows comes over the direct connection. Each side says it for its own direction.
	Moved bool `json:"moved,omitempty"`
}

type link struct {
	ws      *websocket.Conn
	ctx     context.Context
	stop    context.CancelFunc
	private bool // the two may know each other's private addresses: not so with a guest

	// Of the reading side. After in is set, it alone is read here, and watch reads ws.
	frame io.Reader
	in    *quic.Stream

	offers chan offer
	tried  chan struct{} // closed when the attempt has ended; end, conn and stream are set before if it went well
	end    *endpoint
	conn   *quic.Conn
	stream *quic.Stream

	writing sync.Mutex // held for each write, so that nothing is sent through the relay after Moved
	moved   atomic.Bool

	ended chan struct{} // closed when the relay's socket has ended after the reading side moved
	cut   error         // why
}

// newLink starts a connection on ws. If direct is set, both sides can move it; how that went goes to told.
func newLink(ctx context.Context, ws *websocket.Conn, caller, direct, private bool, told func(error)) *link {
	l := &link{ws: ws, private: private, offers: make(chan offer, 1), tried: make(chan struct{}), ended: make(chan struct{})}
	l.ctx, l.stop = context.WithCancel(ctx)
	ws.SetReadLimit(-1)
	if !direct {
		close(l.tried)
		return l
	}
	go func() {
		defer close(l.tried)
		told(l.goDirect(caller))
	}()
	return l
}

func (l *link) say(n note) error {
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return l.ws.Write(l.ctx, websocket.MessageText, b)
}

// goDirect makes the attempt, and moves this side's direction if it succeeds. If not, all stays as it is.
func (l *link) goDirect(caller bool) error {
	ctx, cancel := context.WithTimeout(l.ctx, directTime)
	defer cancel()
	var theirs offer
	if !caller {
		select {
		case theirs = <-l.offers:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	e, err := newEndpoint(ctx, l.private)
	if err != nil {
		return err
	}
	tell := func() error { return l.say(note{Offer: &e.mine}) }
	var q *quic.Conn
	var s *quic.Stream
	if !caller {
		q, s, err = e.answer(ctx, theirs, l.private, tell)
	} else if err = tell(); err == nil {
		select {
		case theirs = <-l.offers:
			q, s, err = e.call(ctx, theirs, l.private)
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	if err == nil {
		err = l.ctx.Err()
	}
	if err != nil {
		e.close()
		return err
	}
	l.end, l.conn, l.stream = e, q, s
	l.writing.Lock()
	defer l.writing.Unlock()
	if err := l.say(note{Moved: true}); err != nil {
		return err
	}
	l.moved.Store(true)
	go l.keepOpen()
	return nil
}

// keepOpen keeps the unused socket at the relay from being forgotten on the way. The relay answers without waking up.
func (l *link) keepOpen() {
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(25 * time.Second):
			if l.ws.Write(l.ctx, websocket.MessageText, []byte("ping")) != nil {
				return
			}
		}
	}
}

// Read gives what the other side sends, in order, whichever way it comes.
func (l *link) Read(p []byte) (int, error) {
	for {
		if l.in != nil {
			n, err := l.in.Read(p)
			return n, l.why(err)
		}
		if l.frame != nil {
			n, err := l.frame.Read(p)
			if err == io.EOF {
				l.frame, err = nil, nil
			}
			if n > 0 || err != nil {
				return n, err
			}
			continue
		}
		kind, r, err := l.ws.Reader(l.ctx)
		if err != nil {
			return 0, endOf(err)
		}
		if kind == websocket.MessageBinary {
			l.frame = r
			continue
		}
		b, err := io.ReadAll(r)
		if err != nil {
			return 0, err
		}
		var n note
		if json.Unmarshal(b, &n) != nil {
			continue // the relay's "pong"
		}
		if n.Offer != nil {
			select {
			case l.offers <- *n.Offer:
			default: // only the first counts
			}
		}
		if n.Moved {
			select {
			case <-l.tried:
			case <-l.ctx.Done():
				return 0, l.ctx.Err()
			}
			if l.stream == nil {
				return 0, errDirectLost
			}
			l.in = l.stream
			go l.watch()
		}
	}
}

func (l *link) Write(p []byte) (int, error) {
	l.writing.Lock()
	defer l.writing.Unlock()
	if l.moved.Load() {
		n, err := l.stream.Write(p)
		return n, l.why(err)
	}
	if err := l.ws.Write(l.ctx, websocket.MessageBinary, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// watch ends the direct connection when the relay ends its own, or is no longer there to do so.
func (l *link) watch() {
	defer close(l.ended)
	for {
		ctx, cancel := context.WithTimeout(l.ctx, 70*time.Second) // a pong comes every 25
		_, _, err := l.ws.Read(ctx)
		cancel()
		if err != nil {
			l.cut = err
			l.conn.CloseWithError(quicCut, "")
			return
		}
	}
}

// How a side closes the direct connection: because it is done, or because the relay has cut it.
const (
	quicDone quic.ApplicationErrorCode = 0
	quicCut  quic.ApplicationErrorCode = 1
)

var errDirectLost = errors.New("the direct connection was lost")

// why turns the direct connection's errors into those the relay's would have given.
func (l *link) why(err error) error {
	var ended *quic.ApplicationError
	switch {
	case err == nil || err == io.EOF:
		return err
	case !errors.As(err, &ended):
		return errDirectLost
	case ended.ErrorCode == quicDone:
		return io.EOF
	}
	select { // the relay tells both sides, and the other may have heard it first
	case <-l.ended:
		return endOf(l.cut)
	case <-time.After(2 * time.Second):
		return errDirectLost
	}
}

// endOf is io.EOF for a socket that was closed in the usual way.
func endOf(err error) error {
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure, websocket.StatusGoingAway:
		return io.EOF
	}
	return err
}

// close ends the connection. If all has been written and nothing more comes, it first gives the other side up to wait
// to read it: QUIC throws away what is still on its way.
func (l *link) close(written bool, wait time.Duration) {
	moved := l.moved.Load()
	if moved && written {
		l.stream.Close()
		select {
		case <-l.conn.Context().Done():
		case <-time.After(wait):
		}
	}
	if moved {
		l.conn.CloseWithError(quicDone, "")
	}
	l.ws.Close(websocket.StatusNormalClosure, "")
	l.stop()
	go func() {
		<-l.tried
		if l.end != nil {
			l.end.close()
		}
	}()
}
