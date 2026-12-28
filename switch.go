package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// The maintenance switch, for a machine on someone else's premises. Closed, the machine is not even connected to the
// relay. It is opened on the machine itself, and closes by itself.
//
//	switch.json          there is one only if the machine has a switch; it says until when it is open
//	open, close          change that file
//	switch (a unit)      makes the machine follow the file: starts and stops the other two units
//
// The other two are not started at boot, and stop with this one, so whatever fails leaves the machine closed.

const (
	switchUnit  = "nlink-switch.service"
	defaultOpen = 8 * time.Hour
	longestOpen = 72 * time.Hour
	// How long a new machine is open for add to try it, should add not come back to close it.
	tryOpen = 5 * time.Minute
)

type switchState struct {
	Opened time.Time `json:"opened,omitzero"`
	Until  time.Time `json:"until,omitzero"`
}

// openAt is false before Opened: a clock that went back must not keep the machine open.
func (s switchState) openAt(now time.Time) bool {
	return !s.Until.IsZero() && !now.Before(s.Opened) && now.Before(s.Until)
}

func switchPath(dir string) string { return filepath.Join(dir, "switch.json") }

func hasSwitch(dir string) bool {
	_, err := os.Stat(switchPath(dir))
	return err == nil
}

func loadSwitch(dir string) (switchState, error) {
	var s switchState
	b, err := os.ReadFile(switchPath(dir))
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	return s, err
}

func saveSwitch(dir string, s switchState) error {
	b, _ := json.Marshal(s)
	return writePrivate(switchPath(dir), append(b, '\n'))
}

// watcher follows the switch. start and stop act on the two units.
type watcher struct {
	dir         string
	start, stop func() error

	open     bool
	settled  bool // the units are known to be as "open" says
	until    time.Time
	limit    time.Duration // the same moment as until, on a clock nobody can set
	lastStop time.Duration
}

// step brings the units in line with the file. up is the time since the watcher started.
func (w *watcher) step(now time.Time, up time.Duration) {
	s, err := loadSwitch(w.dir)
	if err != nil {
		log.Printf("switch: %v; staying closed", err)
	}
	want := err == nil && s.openAt(now)
	if want {
		if !s.Until.Equal(w.until) {
			w.until, w.limit = s.Until, up+s.Until.Sub(now)
			w.settled = false // it may have been closed and opened again since the last look
		}
		want = up < w.limit
	}
	if !want && err == nil && !s.Until.IsZero() { // its time is over
		if err := saveSwitch(w.dir, switchState{}); err != nil {
			log.Print(err)
		}
		record(w.dir, event{What: "closed", By: "time"})
	}
	// Closed is said again now and then, in case something else started a unit.
	if want == w.open && w.settled && (want || up-w.lastStop < time.Minute) {
		return
	}
	act := w.stop
	if want {
		act = w.start
	} else {
		w.lastStop = up
	}
	err = act()
	if err != nil {
		log.Print(err)
	}
	if want != w.open || !w.settled {
		log.Printf("open: %v", want)
	}
	w.open, w.settled = want, err == nil
}

func runSwitch(ctx context.Context, dir string) error {
	w := &watcher{dir: dir,
		start: func() error { return systemctl("start", sshdUnit, serveUnit) },
		stop:  func() error { return systemctl("stop", serveUnit, sshdUnit) },
	}
	began := time.Now()
	for {
		now := time.Now()
		w.step(now.Round(0), now.Sub(began))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

// setSwitch opens the machine until then, or closes it, and returns once that is so.
func setSwitch(dir string, s switchState) error {
	if err := saveSwitch(dir, s); err != nil {
		return err
	}
	want := !s.Until.IsZero()
	if !want { // not left to the watcher: it looks only once a minute for units that something else started
		if err := systemctl("stop", serveUnit, sshdUnit); err != nil {
			return err
		}
	}
	for range 100 {
		up := systemctl("is-active", "--quiet", serveUnit) == nil
		sshd := systemctl("is-active", "--quiet", sshdUnit) == nil
		if up == want && sshd == want {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	if want {
		return errors.New("it did not open: see  nlink service status")
	}
	return errors.New("it may still be open: see  nlink service status")
}

// switchCommand is  open, close  and  status, run on the machine, by a person or by its own screen or button.
func switchCommand(args []string) error {
	fs := newFlags(args[0])
	length := defaultOpen
	asJSON := false
	switch args[0] {
	case "open":
		fs.DurationVar(&length, "for", defaultOpen, "how long, such as 30m or 8h")
	case "status":
		fs.BoolVar(&asJSON, "json", false, "for programs")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New(usage)
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("%s is run on the machine to be reached (Linux)", args[0])
	}
	dir, err := linkDir()
	if err != nil {
		return err
	}
	if args[0] == "status" {
		return status(dir, asJSON)
	}
	if !hasSwitch(dir) {
		return errors.New("this machine has no switch: it is always open.  nlink add --switch  gives it one")
	}
	if args[0] == "close" {
		if err := setSwitch(dir, switchState{}); err != nil {
			return err
		}
		record(dir, event{What: "closed", By: "hand"})
		fmt.Fprintln(stdout, "closed")
		return nil
	}
	if length < time.Minute || length > longestOpen {
		return fmt.Errorf("it can be open for 1m to %s", shortDuration(longestOpen))
	}
	if throughRelay(os.Getenv("SSH_CONNECTION"), ownPort(dir)) {
		return errors.New("this login came through the relay; the switch is for those who are at the machine")
	}
	now := time.Now().Round(0)
	s := switchState{Opened: now, Until: now.Add(length)}
	if err := setSwitch(dir, s); err != nil {
		return err
	}
	record(dir, event{What: "opened", By: "hand", Until: s.Until})
	fmt.Fprintf(stdout, "open until %s\n", shown(s.Until))
	return nil
}

func shortDuration(d time.Duration) string { return strings.TrimSuffix(d.String(), "0m0s") }

type statusReport struct {
	Switch bool      `json:"switch"`
	Open   bool      `json:"open"`
	Until  time.Time `json:"until,omitzero"`
	Recent []event   `json:"recent"`
	Kept   []string  `json:"kept,omitempty"` // in berthd; closing does not end them
}

func status(dir string, asJSON bool) error {
	r := statusReport{Switch: hasSwitch(dir), Recent: recent(dir, 20), Kept: keptSessions()}
	r.Open = systemctl("is-active", "--quiet", serveUnit) == nil
	if s, err := loadSwitch(dir); err == nil && r.Open {
		r.Until = s.Until
	}
	if asJSON {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	switch {
	case r.Open && r.Switch && r.Until.IsZero():
		fmt.Fprintln(stdout, "open, though it should be closed: something else started it. To close it now:  nlink close")
	case r.Open && r.Switch:
		fmt.Fprintf(stdout, "open until %s\n", shown(r.Until))
	case r.Open:
		fmt.Fprintln(stdout, "always open (no switch)")
	default:
		fmt.Fprintln(stdout, "closed")
	}
	if len(r.Kept) > 0 {
		fmt.Fprintf(stdout, "still running in berthd: %s\n", strings.Join(r.Kept, ", "))
	}
	for _, e := range slices.Backward(r.Recent) {
		fmt.Fprintln(stdout, " ", e)
	}
	return nil
}
