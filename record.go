package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"
)

// The record of who came in, and of when the relay was there, kept on the machine for the people it belongs to. It is
// one file a month, kept for 90 days. Someone who is logged in as the same user can edit it: it tells what happened, it
// does not prove it. Each line is a Rheon Protocol v1 record.

type event struct {
	At    time.Time
	What  string // opened, closed; login, logout, refused; connected, disconnected, reconnected, slept; direct
	By    string
	Until time.Time
	Port  string // pairs a logout, and a direct, with its login
	Why   string // for disconnected and reconnected, and for a logout that was not the user's doing

	Direct bool   // of a login: it went over to a direct connection
	Key    string // of a login: the fingerprint
}

var kinds = map[string]string{
	"opened": "switch", "closed": "switch",
	"login": "session", "logout": "session", "refused": "session",
	"connected": "relay", "disconnected": "relay", "reconnected": "relay", "slept": "relay", "direct": "relay",
}

// shown is how a time is printed for people.
func shown(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }

type rheonEvent struct {
	V      int       `json:"v"`
	Source string    `json:"source"`
	Type   string    `json:"type"` // see kinds
	Event  string    `json:"event"`
	TS     time.Time `json:"ts"`
	By     string    `json:"by,omitempty"`
	Until  time.Time `json:"until,omitzero"`
	Port   string    `json:"port,omitempty"`
	Why    string    `json:"why,omitempty"`
	Direct bool      `json:"direct,omitempty"`
	Key    string    `json:"key,omitempty"`
}

func (e event) MarshalJSON() ([]byte, error) {
	return json.Marshal(rheonEvent{1, "nlink", kinds[e.What], e.What, e.At, e.By, e.Until, e.Port, e.Why, e.Direct, e.Key})
}

// UnmarshalJSON also reads the lines written before the record was Rheon's, which had "at" and "what".
func (e *event) UnmarshalJSON(b []byte) error {
	var line struct {
		rheonEvent
		At   time.Time `json:"at"`
		What string    `json:"what"`
	}
	if err := json.Unmarshal(b, &line); err != nil {
		return err
	}
	*e = event{At: line.TS, What: line.Event, By: line.By, Until: line.Until, Port: line.Port, Why: line.Why, Direct: line.Direct, Key: line.Key}
	if line.What != "" {
		e.At, e.What = line.At, line.What
	}
	return nil
}

func (e event) String() string {
	s := shown(e.At) + "  " + e.What
	switch {
	case e.What == "opened":
		s += " until " + shown(e.Until)
	case e.What == "closed" && e.By == "time":
		s += " by itself"
	case e.What == "login" || e.What == "logout" || e.What == "refused":
		s += "  " + e.By
		if e.Direct {
			s += ", direct"
		}
	}
	if e.Why != "" {
		s += "  (" + e.Why + ")"
	}
	return s
}

const (
	recordDays  = 90
	recordLimit = 16 << 20 // a month's file, should something write without end
)

func recordPath(dir string, at time.Time) string {
	return filepath.Join(dir, "record-"+at.Local().Format("2006-01")+".jsonl")
}

// recordFiles lists what there is of the record, oldest first. record.jsonl is what there was before the months.
func recordFiles(dir string) []string {
	months, _ := filepath.Glob(filepath.Join(dir, "record-????-??.jsonl*"))
	// A month's .1 is older than the file beside it.
	slices.SortFunc(months, func(a, b string) int {
		return cmp.Or(strings.Compare(strings.TrimSuffix(a, ".1"), strings.TrimSuffix(b, ".1")), strings.Compare(b, a))
	})
	return append([]string{filepath.Join(dir, "record.jsonl.1"), filepath.Join(dir, "record.jsonl")}, months...)
}

// prune removes the files whose every line is older than the record is kept.
func prune(dir string, now time.Time) {
	oldest := now.AddDate(0, 0, -recordDays)
	for _, path := range recordFiles(dir) {
		st, err := os.Stat(path)
		if err == nil && st.ModTime().Before(oldest) { // last written when its last event happened
			os.Remove(path)
		}
	}
}

// record never stops what it records. It happened now, unless e says when.
func record(dir string, e event) {
	if e.At.IsZero() {
		e.At = time.Now()
	}
	e.At = e.At.Round(time.Second)
	b, _ := json.Marshal(e)
	path := recordPath(dir, e.At)
	if st, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		prune(dir, e.At)
	} else if err == nil && st.Size() > recordLimit {
		os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		log.Print(err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil { // one write, as several processes append
		log.Print(err)
	}
}

// recent returns the last n events about who came in, oldest first; those about the relay are only in the files. A
// logout is known only by its port, and is left out when its login is not: every connection ends, also those that never
// got in.
func recent(dir string, n int) []event {
	all := []event{}
	in := map[string]string{}
	login := map[string]int{} // where in all the login on this port is
	early := map[string]bool{}
	for _, path := range recordFiles(dir) {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for line := range bytes.Lines(b) {
			var e event
			if json.Unmarshal(line, &e) != nil {
				continue
			}
			if e.What == "direct" { // said of the login, which may come before or after
				if i, ok := login[e.Port]; ok {
					all[i].Direct = true
				} else {
					early[e.Port] = true
				}
			}
			if kinds[e.What] == "relay" {
				continue
			}
			switch e.What {
			case "login":
				in[e.Port], login[e.Port] = e.By, len(all)
				e.Direct = early[e.Port]
				delete(early, e.Port)
			case "logout":
				who, ok := in[e.Port]
				delete(login, e.Port)
				delete(early, e.Port)
				if !ok {
					continue
				}
				delete(in, e.Port)
				e.By = who
			case "closed":
				clear(in)
			}
			all = append(all, e)
		}
	}
	return all[max(0, len(all)-n):]
}

// keyOnPort is the fingerprint of the key that logged in from port since then, or "".
func keyOnPort(dir, port string, since time.Time) string {
	key := ""
	for _, path := range recordFiles(dir) {
		b, _ := os.ReadFile(path)
		for line := range bytes.Lines(b) {
			var e event
			if json.Unmarshal(line, &e) == nil && e.What == "login" && e.Port == port && !e.At.Before(since.Truncate(time.Second)) {
				key = e.Key
			}
		}
	}
	return key
}

// refused is a connection that named a user and did not get in. One that only looks and leaves names none.
var refused = regexp.MustCompile(`(?:Connection closed by|Disconnected from|Disconnecting) (?:authenticating|invalid) user (\S{1,64})\S* 127\.0\.0\.1 port (\d+)`)

var accepted = regexp.MustCompile(`Accepted publickey for \S+ from 127\.0\.0\.1 port (\d+) ssh2: \S+ (SHA256:\S+)`)

// loginWatcher passes sshd's log on, and records each login in it.
type loginWatcher struct {
	dir  string
	out  io.Writer
	rest []byte
}

func (w *loginWatcher) Write(b []byte) (int, error) {
	w.out.Write(b)
	w.rest = append(w.rest, b...)
	for {
		line, rest, ok := bytes.Cut(w.rest, []byte("\n"))
		if !ok {
			break
		}
		w.rest = rest
		if m := accepted.FindSubmatch(line); m != nil {
			record(w.dir, event{What: "login", By: keyOwner(w.dir, string(m[2])), Port: string(m[1]), Key: string(m[2])})
		} else if m := refused.FindSubmatch(line); m != nil && !ownProbe(w.dir, string(m[2])) {
			record(w.dir, event{What: "refused", By: string(m[1]), Port: string(m[2])})
		}
	}
	if len(w.rest) > 64<<10 {
		w.rest = nil
	}
	return len(b), nil
}

// blip is how long the relay can be away before that is recorded as an outage. Several times a day the connection
// ends and is back a second later.
const blip = 10 * time.Second

// relayLog turns what serve sees of the relay into the record: a change, not every attempt, since a machine that is
// offline tries again twice a minute.
type relayLog struct {
	write func(event)
	blip  time.Duration

	mu      sync.Mutex
	up      bool
	was     bool        // it has been up since serve started
	lost    event       // the outage that may still turn out to be a blip
	pending *time.Timer // writes lost; nil once it is written or was a blip
}

func (l *relayLog) on(what, why string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch what {
	case "connected":
		if l.pending != nil && l.was {
			l.write(event{What: "reconnected", Why: l.lost.Why})
		} else {
			l.write(event{What: "connected"})
		}
		l.forget()
		l.up, l.was = true, true
	case "disconnected":
		if l.pending != nil || (l.lost.What != "" && !l.up) {
			return // the first reason is the one that tells
		}
		l.up = false
		l.lost = event{At: time.Now(), What: what, Why: why}
		var t *time.Timer
		t = time.AfterFunc(l.blip, func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.pending == t {
				l.flush()
			}
		})
		l.pending = t
	case "stopped": // serve is ending: whatever waits is written now, or never
		if l.pending != nil {
			l.flush()
		} else if l.up {
			l.write(event{What: "disconnected", Why: "nlink was stopped"})
		}
		l.up = false
	default:
		l.write(event{What: what, Why: why})
	}
}

func (l *relayLog) flush() {
	l.write(l.lost)
	l.pending.Stop()
	l.pending = nil
}

func (l *relayLog) forget() {
	if l.pending != nil {
		l.pending.Stop()
	}
	l.pending, l.lost = nil, event{}
}

// reason says why a connection to the relay ended, for the people the machine belongs to: no addresses or ids.
func reason(err error) string {
	var ce websocket.CloseError
	var dns *net.DNSError
	var get *url.Error
	switch {
	case errors.As(err, &ce):
		return fmt.Sprintf("the relay closed it: %s (%d)", ce.Reason, int(ce.Code))
	case errors.As(err, &dns):
		return "the relay's name could not be looked up: " + dns.Err
	case errors.Is(err, context.DeadlineExceeded):
		return "the relay did not answer"
	case errors.As(err, &get):
		return "the relay could not be reached: " + get.Err.Error()
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the connection was cut without a reason"
	}
	return err.Error()
}

func probePath(dir string) string { return filepath.Join(dir, "probe.port") }

// ownProbe tells whether the connection from port was serve looking at sshd a moment ago.
func ownProbe(dir, port string) bool {
	st, err := os.Stat(probePath(dir))
	if err != nil || time.Since(st.ModTime()) > time.Minute {
		return false
	}
	b, err := os.ReadFile(probePath(dir))
	return err == nil && string(b) == port
}

// keyOwner is the comment beside the key in authorized_keys, such as nlink@laptop.
func keyOwner(dir, fingerprint string) string {
	f, err := os.Open(filepath.Join(dir, "authorized_keys"))
	if err != nil {
		return fingerprint
	}
	defer f.Close()
	for lines := bufio.NewScanner(f); lines.Scan(); {
		k, comment, _, _, err := ssh.ParseAuthorizedKey(lines.Bytes())
		if err == nil && ssh.FingerprintSHA256(k) == fingerprint && comment != "" {
			return comment
		}
	}
	return fingerprint
}
