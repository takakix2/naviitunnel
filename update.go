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

const updateScript = `sh -c 'd="$HOME/.nlink/bin"; echo "` + bannerPrefix + `$(uname -s) $(uname -m) $(sha256sum < "$d/nlink" | cut -c 1-64)"; ` +
	`read n || exit 1; umask 077; head -c "$n" | gzip -dc > "$d/.new" && chmod 755 "$d/.new" && exec "$d/.new" replace'`

const (
	undoAfter = time.Minute
	undoUnit  = "nlink-undo"
)

type updateReply struct {
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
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
	cmd.Wait() // the restart has cut it off, or there is a better error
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
		settle, err := sshTo(name, m, "~/.nlink/bin/nlink settle "+sum)
		if err != nil {
			return false, err
		}
		settle.Stdin, settle.Stdout, settle.Stderr = nil, nil, nil
		if b, err := settle.Output(); err == nil {
			if _, err := readUpdateReply(bufio.NewReader(bytes.NewReader(b))); err == nil {
				return true, nil
			}
		}
	}
}

// sendUpdate returns the SHA-256 of what was sent, or "" if there was no need.
func sendUpdate(in io.Writer, out *bufio.Reader, bin string) (string, error) {
	system, arch, there, err := readBanner(out)
	if err != nil {
		return "", err
	}
	if system != "Linux" {
		return "", errors.New("there is no nlink there that could be updated")
	}
	program, err := programFor(arch, bin)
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
	return systemctl("--no-block", "restart", unit)
}

func prepareReplacing() (unit string, err error) {
	dir, err := linkDir()
	if err != nil {
		return "", err
	}
	if systemctl("is-active", "--quiet", serveUnit) != nil {
		return "", errors.New("nlink does not run as a service there, so it can only be updated by hand")
	}
	// The own sshd goes on as it is: it would take everybody's work with it. With a switch it cannot be left out.
	unit = serveUnit
	if hasSwitch(dir) {
		unit = switchUnit
	}
	now := programPath(dir)
	before, next := now+".prev", filepath.Join(filepath.Dir(now), ".new")
	// Set first: whatever happens from here on, the machine is back in a minute. The name is taken while one runs.
	undo := exec.Command("systemd-run", "--user", "--quiet", "--collect", "--unit="+undoUnit, fmt.Sprintf("--on-active=%ds", int(undoAfter.Seconds())),
		"--timer-property=AccuracySec=1s", "/bin/sh", "-c", `mv -f "$1" "$2"; systemctl --user restart "$3"`, "sh", before, now, unit)
	undo.Env = systemctlCommand().Env
	if b, err := undo.CombinedOutput(); err != nil {
		return "", fmt.Errorf("it may be being updated right now: %w", errors.New(strings.TrimSpace(string(b))))
	}
	if err = copyFile(now, before); err == nil {
		err = os.Rename(next, now)
	}
	if err != nil {
		systemctl("stop", undoUnit+".timer")
		return "", err
	}
	return unit, nil
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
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
	pid, err := systemctlCommand("show", "-p", "MainPID", "--value", serveUnit).Output()
	if err != nil {
		return err
	}
	f, err := os.Open("/proc/" + strings.TrimSpace(string(pid)) + "/exe")
	if err != nil {
		return err
	}
	defer f.Close()
	if runs, err := sumOf(f); err != nil || runs != sum {
		return errors.Join(err, errors.New("another nlink still runs"))
	}
	if err := systemctl("stop", undoUnit+".timer"); err != nil {
		return err
	}
	os.Remove(programPath(dir) + ".prev")
	b, _ := json.Marshal(updateReply{Done: true})
	_, err = out.Write(append(b, '\n'))
	return err
}

func updateCommand(ctx context.Context, args []string, out io.Writer) error {
	fs := newFlags("update")
	bin := fs.String("bin", "", "the nlink program for that machine, if it is not next to this one")
	var names []string
	for len(args) > 0 { // flags may follow the names
		if err := fs.Parse(args); err != nil {
			return err
		}
		if args = fs.Args(); len(args) > 0 {
			names, args = append(names, args[0]), args[1:]
		}
	}
	all, err := loadMachines()
	if err != nil {
		return err
	}
	maps.DeleteFunc(all, func(_ string, m machine) bool { return m.Guest != nil || m.HostKey == "" })
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(all))
	}
	failed := false
	for _, name := range names {
		m, ok := all[name]
		if !ok {
			return fmt.Errorf("no machine is called %s. See  nlink list  and  nlink help", name)
		}
		switch changed, err := updateMachine(ctx, name, m, *bin); {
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
