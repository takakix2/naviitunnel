package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/term"
)

// --keep enters a berthd session on the machine instead of a plain shell. berthd owns that shell, so it outlives the
// connection; this side only goes back in when the connection is cut.

const (
	exitCut     = 255 // ssh's own, for a connection that failed or was lost
	exitNoBerth = 69  // ours, from the scripts below
	exitGone    = 70

	longestRetry = 30 * time.Second
	steadyAfter  = 30 * time.Second // longer than an attempt that finds nobody
)

// keepScript is for the machine's sh, whatever the login shell is. It must hold no single quote.
//
// berthd leaves the service this login belongs to only if it can find the user's systemd. An sshd without PAM, which
// ours is, does not say where that is, and berthd would then end together with our sshd.
func keepScript(what string) string { return `exec sh -c '` + withBerth(what) + `'` }

func withBerth(what string) string {
	return `PATH="$HOME/.local/bin:$PATH"; r="/run/user/$(id -u)"; ` +
		`if [ -z "$XDG_RUNTIME_DIR" ] && [ -d "$r" ]; then export XDG_RUNTIME_DIR="$r"; fi; ` + what
}

var hasBerth = keepScript(fmt.Sprintf(`command -v berth >/dev/null || exit %d`, exitNoBerth))

// attachTo opens a session. Going back in must not make a new one in place of one that has ended.
func attachTo(session string, again bool) string {
	attach := "exec berth attach " + session
	if again {
		there := `berth ls | grep -q "^[* ]*` + strings.ReplaceAll(session, ".", "[.]") + ` "`
		attach = fmt.Sprintf("%s || exit %d; %s", there, exitGone, attach)
	}
	return keepScript(attach)
}

func enterKept(ctx context.Context, name string, m machine, args []string) error {
	session := pcName()
	switch {
	case len(args) > 1:
		return errors.New("--keep takes one name at most:  nlink NAME --keep [SESSION]")
	case len(args) == 1:
		session = args[0]
		if !validName.MatchString(session) {
			return badName(session)
		}
	}
	if m.Guest != nil {
		return errors.New("--keep is not for invited computers: what runs there would outlast the invitation")
	}
	keyboard := int(os.Stdin.Fd())
	asItWas, err := term.GetState(keyboard)
	if err != nil {
		return errors.New("--keep needs a terminal; without one, use  berth send  and  berth peek  on the machine")
	}
	// Asked first and apart, so that from here on a failure of ssh means a cut and not a login that never worked.
	probe, err := sshTo(name, m, hasBerth)
	if err != nil {
		return err
	}
	probe.Stdin = nil
	if err := probe.Run(); probe.ProcessState != nil && probe.ProcessState.ExitCode() == exitNoBerth {
		fmt.Fprintf(stderr, "%s has no berthd, so this shell will end with the connection\n", name)
		return enter(ctx, name, nil)
	} else if err != nil {
		return err
	}
	fmt.Fprintf(stderr, "── %s ──\n", name)
	once := func(again bool) (int, string, error) {
		// Silence is noticed within a minute, not after 3: being cut costs little here.
		cmd, err := sshAsking(10, name, m, "-t", attachTo(session, again))
		if err != nil {
			return 0, "", err
		}
		var said bytes.Buffer
		cmd.Stderr = &said
		cmd.WaitDelay = 2 * time.Second // the ProxyCommand has this pipe too
		err = cmd.Run()
		term.Restore(keyboard, asItWas) // in case a cut ssh did not; with Git's, Ctrl-C was seen to stop us late
		if cmd.ProcessState == nil {
			return 0, "", err
		}
		return cmd.ProcessState.ExitCode(), said.String(), nil
	}
	return keepGoing(ctx, name, session, once, stderr)
}

// resetTerminal undoes what a program that was cut off may have left on: the other screen, the mouse, pasting marks,
// a hidden cursor.
const resetTerminal = "\x1b[?1047l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1004l\x1b[?2004l\x1b[?9001l\x1b[?1l\x1b[?25h\x1b[0m\r\n"

// keepGoing runs once until it ends by itself, and again whenever the connection was cut.
func keepGoing(ctx context.Context, name, session string, once func(again bool) (code int, said string, err error), say io.Writer) error {
	stopped := func() {
		fmt.Fprintf(say, "\nstopped. What runs in %s goes on; to go back:  nlink %s --keep %s\n", session, name, session)
	}
	delay := time.Second
	told := ""
	for again := false; ; again = true {
		start := time.Now()
		code, said, err := once(again)
		if err != nil {
			return err
		}
		if ctx.Err() != nil || code < 0 || code > 255 { // ssh got the Ctrl-C, perhaps before we did
			stopped()
			return nil
		}
		switch {
		case code == exitGone:
			fmt.Fprintf(say, "%s is not there any more: it ended, or %s was restarted\n", session, name)
			return nil
		case code != exitCut:
			io.WriteString(say, said)
			if code != 0 {
				return fmt.Errorf("%s on %s ended with %d", session, name, code)
			}
			return nil
		case refusedForGood(said):
			io.WriteString(say, said)
			return errors.New("not trying again")
		}
		if time.Since(start) > steadyAfter {
			delay, told = time.Second, ""
		}
		if !again || told == "" {
			fmt.Fprintf(say, "%scut off from %s; going back in. Ctrl-C to stop\n", resetTerminal, name)
			told = " "
		} else if why := reasonIn(said); why != told {
			fmt.Fprintf(say, "  not yet: %v\n", why)
			told = why
		}
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
		if ctx.Err() != nil {
			stopped()
			return nil
		}
		delay = min(delay*2, longestRetry)
	}
}

// refusedForGood tells an answer that will not change from a connection that may come back.
func refusedForGood(said string) bool {
	for _, s := range []string{"Permission denied", "Host key verification failed", "no longer enrolled"} {
		if strings.Contains(said, s) {
			return true
		}
	}
	return false
}

// reasonIn picks what to show of what ssh said. Our own ProxyCommand knows best why; ssh only sees it end.
func reasonIn(said string) string {
	why := "no reason given"
	for line := range strings.Lines(said) {
		line = strings.TrimSpace(line)
		if own, ok := strings.CutPrefix(line, "nlink: "); ok {
			return own
		}
		if line != "" {
			why = line
		}
	}
	return why
}

// keptSessions names what berthd is running on this machine, whoever started it.
func keptSessions() []string {
	out, err := exec.Command("sh", "-c", withBerth("exec berth ls --json")).Output()
	var r struct {
		Sessions []struct{ Name string }
	}
	if err != nil || json.Unmarshal(out, &r) != nil { // no berthd, or one from before --json
		return nil
	}
	var names []string
	for _, s := range r.Sessions {
		names = append(names, s.Name)
	}
	return names
}
