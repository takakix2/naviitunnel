package main

// Putting this computer's version of nlink on a machine that has one already, through that one. What is replaced is what
// one comes in by, so the machine takes the new one back by itself unless somebody comes in through it in time.
//
//	here                                     there
//	                                    ◀──  banner: system, architecture, SHA-256 of its nlink (from updateScript)
//	size, then the program, compressed ──▶  saved beside it, then run as  nlink replace
//	                                    ◀──  updateReply; the undoing is set for undoAfter from now, and nlink restarts
//	(a new login)   nlink settle SHA-256 ──▶
//	                                    ◀──  updateReply: whether that one runs; then it stays

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const updateScript = `sh -c 'd="$HOME/.nlink/bin"; echo "` + bannerPrefix + `$(uname -s) $(uname -m) $({ sha256sum || shasum -a 256; } < "$d/nlink" 2>/dev/null | cut -c 1-64)"; ` +
	`read n || exit 1; umask 077; head -c "$n" | gzip -dc > "$d/.new" && chmod 755 "$d/.new" && exec "$d/.new" replace'`

const (
	undoAfter = time.Minute
	undoUnit  = "nlink-undo"
)

type updateReply struct {
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
	Sum   string `json:"sum,omitempty"` // from renew: SHA-256 of the new one, or "" if there is none
}

func sumOf(r io.Reader) (string, error) {
	h := sha256.New()
	_, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), err
}

// readUpdateReply skips what a login shell may print of its own.
func readUpdateReply(r *bufio.Reader) (a updateReply, err error) {
	for {
		line, err := r.ReadBytes('\n')
		if json.Unmarshal(line, &a) == nil && (a.Done || a.Error != "") {
			if a.Error != "" {
				return a, errors.New(a.Error)
			}
			return a, nil
		}
		if err != nil {
			return a, errors.New("it stopped answering")
		}
	}
}

// updateMachine returns false if the machine has this version already.
func updateMachine(ctx context.Context, name string, m machine, bin string) (bool, error) {
	cmd, err := sshTo(name, m, updateScript)
	if err != nil {
		return false, err
	}
	var why bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, &why
	in, err := cmd.StdinPipe()
	if err != nil {
		return false, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false, err
	}
	if err := cmd.Start(); err != nil {
		return false, err
	}
	sum, err := sendUpdate(in, bufio.NewReader(out), bin)
	in.Close()
	werr := cmd.Wait()               // the restart has cut it off, or there is a better error
	if errors.Is(err, errNoSystem) { // whether it can be reached at all is not to be told from what cmd.exe makes of the script
		if a, said := askToRenew(name, m); a != nil {
			sum, err = a.Sum, nil
			if a.Error != "" {
				err = errors.New(a.Error)
			}
			why.Reset()
			why.WriteString(said)
		} else if neverIn(werr) {
			err = errNoLogin
		}
	}
	if err != nil {
		if said := strings.TrimSpace(why.String()); said != "" {
			err = fmt.Errorf("%w\n%s", err, said)
		}
		return false, err
	}
	if sum == "" {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, undoAfter+20*time.Second)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return false, errors.New("the new nlink could not be reached there, so the machine goes back to the one it had")
		case <-time.After(time.Second):
		}
		if out, _, err := runThere(name, m, "~/.nlink/bin/nlink settle "+sum, runSettle, sum+"\n"); err == nil {
			if _, err := readUpdateReply(bufio.NewReader(strings.NewReader(out))); err == nil {
				return true, nil
			}
		}
	}
}

// errNoSystem is for a machine that has no sh to say what it is.
var errNoSystem = errors.New("there is no nlink there that could be updated")

// askToRenew has a machine with Windows get the newest release by itself. It returns nil if that is no such machine.
func askToRenew(name string, m machine) (a *updateReply, said string) {
	cmd, err := sshTo(name, m, "-s", runUpdate)
	if err != nil {
		return nil, ""
	}
	var why bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, &why
	out, _ := cmd.Output() // cut off by the restart
	for line := range bytes.Lines(out) {
		if json.Unmarshal(line, &a) == nil && a != nil {
			return a, why.String()
		}
	}
	return nil, ""
}

// sendUpdate returns the SHA-256 of what was sent, or "" if there was no need.
func sendUpdate(in io.Writer, out *bufio.Reader, bin string) (string, error) {
	system, arch, there, err := readBanner(out)
	if err != nil || programNames[system] == "" {
		return "", errNoSystem
	}
	program, err := programFor(system, arch, bin)
	if err != nil {
		return "", err
	}
	sum, _ := sumOf(bytes.NewReader(program))
	if sum == there {
		return "", nil
	}
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	z.Write(program)
	z.Close()
	if err := sendProgram(in, packed.Bytes()); err != nil {
		return "", err
	}
	_, err = readUpdateReply(out)
	return sum, err
}

// replace is run on the machine, as the new program.
func replace(out io.Writer) error {
	signal.Ignore(syscall.SIGHUP) // the restart ends the login that this came by
	say := func(a updateReply) {
		b, _ := json.Marshal(a)
		out.Write(append(b, '\n'))
	}
	unit, err := prepareReplacing()
	if err != nil {
		say(updateReply{Error: err.Error()})
		return err
	}
	say(updateReply{Done: true})
	time.Sleep(500 * time.Millisecond) // for the answer to get there
	return services.restart(unit)
}

var errNotAService = errors.New("nlink does not run as a service there, so it can only be updated by hand")

func prepareReplacing() (unit string, err error) {
	dir, err := linkDir()
	if err != nil {
		return "", err
	}
	if !services.active(serveUnit) {
		return "", errNotAService
	}
	// The own sshd goes on as it is: it would take everybody's work with it. With a switch it cannot be left out.
	unit = serveUnit
	if hasSwitch(dir) {
		unit = switchUnit
	}
	now := programPath(dir)
	before, next := now+".prev", filepath.Join(filepath.Dir(now), ".new")
	// Set first: whatever happens from here on, the machine is back in a minute. The name is taken while one runs.
	if err := services.undoLater(before, now, unit); err != nil {
		return "", fmt.Errorf("it may be being updated right now: %w", err)
	}
	if err = copyFile(now, before); err == nil {
		err = os.Rename(next, now)
	}
	if err != nil {
		services.keep()
		return "", err
	}
	return unit, nil
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	// Never into a file that is there: a Mac kills what runs from a file whose contents have changed.
	if err := os.Remove(to); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(to, b, 0o755)
}

// settle is run on the machine by whoever came in through the new program: it stays, if it is the one that runs.
func settle(sum string, out io.Writer) error {
	dir, err := linkDir()
	if err != nil {
		return err
	}
	if runs, err := services.program(serveUnit); err != nil || runs != sum {
		return errors.Join(err, errors.New("another nlink still runs"))
	}
	if err := services.keep(); err != nil {
		return err
	}
	os.Remove(programPath(dir) + ".prev")
	b, _ := json.Marshal(updateReply{Done: true})
	_, err = out.Write(append(b, '\n'))
	return err
}

// updatable tells whether this computer may put its nlink there.
func (m machine) updatable() bool { return m.Guest == nil && m.HostKey != "" }

// updateHere brings this computer's own nlink up to date. That there is no telling is no reason to leave the machines.
func updateHere(ctx context.Context, out io.Writer) (updated bool, err error) {
	r, err := lookForRelease(ctx)
	if err != nil {
		fmt.Fprintf(out, "could not see whether there is a newer version: %v\n", err)
		return false, nil
	}
	if r == nil {
		fmt.Fprintf(out, "this computer is up to date (%s)\n", release)
		return false, nil
	}
	fmt.Fprintf(out, "updating this computer to %s...\n", r.Version)
	if err := updateSelf(ctx, r); err != nil {
		return false, err
	}
	fmt.Fprintf(out, "this computer was updated to %s\n", r.Version)
	return true, nil
}

func updateCommand(ctx context.Context, args []string, out io.Writer) error {
	fs := newFlags("update")
	bin := fs.String("bin", "", "the nlink program for that machine, if it is not next to this one")
	machines := fs.Bool("machines", false, "only the machines, not this computer")
	var names []string
	for len(args) > 0 { // flags may follow the names
		if err := fs.Parse(args); err != nil {
			return err
		}
		if args = fs.Args(); len(args) > 0 {
			names, args = append(names, args[0]), args[1:]
		}
	}
	if len(names) == 0 && *bin == "" && !*machines && !ownRelay() {
		if updated, err := updateHere(ctx, out); err != nil {
			return err
		} else if updated { // the new one knows best how to go on
			self, err := os.Executable()
			if err != nil {
				return err
			}
			cmd := exec.CommandContext(ctx, self, "update", "--machines")
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		}
	}
	return updateAll(ctx, names, *bin, out)
}

// updateAll updates the machines of these names, or without any all of them.
func updateAll(ctx context.Context, names []string, bin string, out io.Writer) error {
	all, err := loadMachines()
	if err != nil {
		return err
	}
	maps.DeleteFunc(all, func(_ string, m machine) bool { return !m.updatable() })
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(all))
	}
	failed := false
	for _, name := range names {
		m, ok := all[name]
		if !ok {
			return fmt.Errorf("no machine is called %s. See  nlink list  and  nlink help", name)
		}
		switch changed, err := updateMachine(ctx, name, m, bin); {
		case err != nil:
			fmt.Fprintf(out, "%s was not updated: %v\n", name, err)
			failed = true
		case changed:
			fmt.Fprintf(out, "%s was updated\n", name)
		default:
			fmt.Fprintf(out, "%s is up to date\n", name)
		}
	}
	if failed {
		return errors.New("not all machines were updated")
	}
	return nil
}
