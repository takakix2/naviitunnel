package main

// Adding a machine by a code, for one that nobody can ssh to yet, such as most PCs with Windows, or that is on another
// network. The owner's computer makes the code; whoever sits at the machine runs a line with it there. All three
// messages lie at the relay for a while, encrypted with keys made from the code (code.go).
//
//	here                               there
//	toAdd: who asks, addRequest   ──▶  asks whoever sits there; makes its keys
//	                              ◀──  added: id, host key, user, host name
//	(enrolled at the relay)
//	lastWord: the roster, or why not ▶ the service starts
//	(one login through the relay, as a check)
//
// Whoever else gets the code can answer in the machine's place, once; so what was added is shown with its user and host.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode"
)

const (
	addWithin  = 10 * time.Minute // for the line to be run
	saidWithin = 2 * time.Minute  // for the answer to it
)

type toAdd struct {
	Add  addRequest `json:"add"`
	From string     `json:"from"` // what the computer that asks calls itself
}

type added struct {
	addReply
	Host string `json:"host"`
}

type lastWord struct {
	Roster []byte `json:"roster,omitempty"` // as sendRoster writes it
	Error  string `json:"error,omitempty"`
}

func readToAdd(text []byte) (t toAdd, ok bool) {
	return t, json.Unmarshal(text, &t) == nil && t.Add.Key != "" && checkName(t.From) == nil
}

// waitFor fetches what will be left under a code until it is there.
func waitFor(ctx context.Context, relay, code, kind string, within, every time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	for {
		text, _, err := fetchKind(ctx, relay, code, kind)
		if err == nil {
			return text, nil
		}
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-time.After(every): // whatever it was: the network may have been away for a moment
		}
	}
}

// addByCode is the owner's side. show is given the code, for the line to be run on the machine.
func addByCode(ctx context.Context, c config, pub string, o addOptions, errOut io.Writer, step func(string), show func(code string)) (used, note string, err error) {
	if o.mode == "switch" {
		return "", "", errors.New("--switch needs the machine's address")
	}
	if _, err := groupToAddTo(ctx, c); err != nil {
		return "", "", err
	}
	code := newCode()
	ask := toAdd{Add: addRequest{Relay: c.Relay, Key: pub, Mode: "always", Group: c.Group}, From: pcName()}
	if err := c.leaveAs(ctx, theLetter, code, ask, time.Now().Add(addWithin), true); err != nil {
		return "", "", err
	}
	step(stepWaiting)
	show(code)
	text, err := waitFor(ctx, c.Relay, code, itsAnswer, addWithin, 2*time.Second)
	if errors.Is(err, context.DeadlineExceeded) {
		return "", "", errors.New("nobody ran it on the machine in time. Start again for a new line")
	} else if err != nil {
		return "", "", err
	}
	step(stepInstalling)
	var got added
	if err := json.Unmarshal(text, &got); err != nil {
		return "", "", errors.New("unexpected reply")
	}
	if got.Error != "" {
		return "", "", fmt.Errorf("the machine says: %w", errors.New(got.Error))
	}
	var roster bytes.Buffer
	name, err := nameFor(o.name, got.Host)
	var g *group
	if err == nil {
		g, err = groupToAddTo(ctx, c) // as it is now: it was a while
	}
	if err == nil {
		err = takeIn(ctx, c, g, name, got.addReply, &roster)
	}
	last := lastWord{Roster: roster.Bytes()}
	if err != nil {
		last = lastWord{Error: err.Error()}
	}
	if lerr := c.leaveAs(ctx, lastLetter, code, last, time.Now().Add(saidWithin), false); err == nil {
		err = lerr
	}
	if err != nil {
		return "", "", err
	}
	step(stepChecking)
	// A machine that was added before may still answer with the service that is just being replaced.
	for try := 1; ; try++ {
		var said bytes.Buffer
		if err = tryIt(ctx, c, name, &said); err == nil {
			break
		}
		if try == 3 || ctx.Err() != nil {
			errOut.Write(said.Bytes())
			return "", "", err
		}
		time.Sleep(3 * time.Second)
	}
	host := strings.Map(func(r rune) rune { // it is whatever that machine says
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, got.Host)
	return name, fmt.Sprintf("%s is %s on %s", name, readUser(got.User), host), nil
}

// addLine is the code in a command for one kind of machine.
type addLine struct {
	For  string `json:"for"` // "windows", "unix", or "" for one that has nlink
	Text string `json:"text"`
}

func addLines(ctx context.Context, c config, code string) []addLine {
	if !c.givesProgram(ctx, "/join") {
		return []addLine{{"", joinCommand(c.Relay, code)}}
	}
	return []addLine{{"windows", powerShellLine(c.Relay, code)}, {"unix", shellLine(c.Relay, code)}}
}

func tellAddCode(ctx context.Context, c config, code string, say io.Writer) {
	for _, l := range addLines(ctx, c, code) {
		switch l.For {
		case "windows":
			fmt.Fprint(say, "Run this on the machine to add, within 10 minutes.\n")
			fmt.Fprintf(say, "\nWindows (PowerShell):\n\n  %s\n", l.Text)
		case "unix":
			fmt.Fprintf(say, "\nLinux or Mac:\n\n  %s\n\n", l.Text)
		default:
			fmt.Fprintf(say, "Run this on the machine; it needs nlink first:\n\n  %s\n\n", l.Text)
		}
	}
	fmt.Fprintln(say, "Waiting for it...")
}

func shellLine(relay, code string) string {
	return fmt.Sprintf("curl -fsSL %s/join | sh -s -- %s", relay, code)
}

func powerShellLine(relay, code string) string {
	return fmt.Sprintf(`iex "& { $(irm %s/join.ps1) } %s"`, relay, code)
}

// becomeMachine is the machine's side.
func becomeMachine(ctx context.Context, relay, code string, t toAdd, sure bool, in io.Reader, say io.Writer) error {
	if !canBeReached() {
		return fmt.Errorf("there is no way yet to log in to a computer with %s", runtime.GOOS)
	}
	asked, err := checkRelayURL(t.Add.Relay)
	if err != nil {
		return err
	}
	if asked != relay {
		return errors.New("that code is for another relay")
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	user, err := userName()
	if err != nil {
		return err
	}
	if _, err := writeUser(user); err != nil { // there is no point in asking then
		leaveAnswer(ctx, relay, code, added{addReply: addReply{Error: err.Error()}})
		return err
	}
	if !sure {
		fmt.Fprintf(say, "The computer %q asks to log in to this one (%s) from anywhere, as %s.\nIt could do all that %s can do here. Only agree if you or someone you trust made this code. Agree? [y/N] ",
			t.From, host, user, user)
		if !yes(in) {
			return errNothingDone
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	// Only the relay's time is of interest: the proof is good for minutes, and this machine's clock may be wrong.
	_, at, err := fetchKind(ctx, relay, code, theLetter)
	if err != nil {
		return err
	}
	t.Add.TS = at.Unix()
	sshd, reply, err := prepare(home, t.Add)
	if err != nil {
		leaveAnswer(ctx, relay, code, added{addReply: addReply{Error: err.Error()}})
		return err
	}
	if err := leaveAnswer(ctx, relay, code, added{reply, host}); err != nil {
		return err
	}
	text, err := waitFor(ctx, relay, code, lastLetter, saidWithin, time.Second)
	if err != nil {
		return errors.New("the computer that made the code did not answer. Start again there")
	}
	var last lastWord
	if err := json.Unmarshal(text, &last); err != nil {
		return err
	}
	if last.Error != "" {
		return errors.New(last.Error)
	}
	held, _, rosterErr := readRosterLine(last.Roster)
	if err := cmp.Or(rosterErr, startOver(dirIn(home), reply.ID, t.Add.Key, held)); err != nil {
		return err
	}
	note, _, err := begin(home, sshd, reply.User, t.Add.Mode)
	if err != nil {
		return err
	}
	fmt.Fprintf(say, "Done. %q can log in to this computer from anywhere now.\nTo end that:  %s service uninstall\n", t.From, howToRun())
	if note != "" {
		fmt.Fprintf(say, "\n%s\n", note)
	}
	return nil
}
