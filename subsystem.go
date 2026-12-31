package main

// How one nlink runs another one on a machine it can log in to. On Linux and Mac that is a command for sh. Windows has
// none, and its login shell can be anything, so there our sshd has names of its own for them, as it has for sftp.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// These are subsystems of our sshd on Windows, and what each of them runs.
const (
	runRoster = "nlink-roster"
	runGuest  = "nlink-guest"
	runUpdate = "nlink-update"
	runSettle = "nlink-settle"
)

func ownSubsystems(program string) string {
	var b strings.Builder
	for _, s := range [][2]string{{runRoster, "roster"}, {runGuest, "guest"}, {runUpdate, "renew"}, {runSettle, "settle"}} {
		fmt.Fprintf(&b, "Subsystem %s \"%s\" %s\n", s[0], program, s[1])
	}
	return b.String()
}

// runThere runs one of our commands on a machine: script where there is sh, else the subsystem.
func runThere(name string, m machine, script, subsystem, in string) (out, said string, err error) {
	run := func(args ...string) (string, string, error) {
		cmd, err := sshTo(name, m, args...)
		if err != nil {
			return "", "", err
		}
		var out, said bytes.Buffer
		cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(in), &out, &said
		err = runWithin(answerWithin, cmd)
		return out.String(), said.String(), err
	}
	out, said, err = run(script)
	if err != nil && out == "" && noShell(err) {
		if o, s, err := run("-s", subsystem); err == nil || o != "" {
			return o, s, err
		}
	}
	return out, said, err
}

// answerWithin is long enough for a person who has a passphrase to type.
const answerWithin = 2 * time.Minute

var errNoAnswer = errors.New("it did not answer")

// runWithin is cmd.Run, but gives up when the time is over.
func runWithin(limit time.Duration, cmd *exec.Cmd) error {
	cmd.WaitDelay = 3 * time.Second // for what ssh has started and left behind with its output
	if err := cmd.Start(); err != nil {
		return err
	}
	var late atomic.Bool
	timer := time.AfterFunc(limit, func() {
		late.Store(true)
		if runtime.GOOS == "windows" || cmd.Process.Signal(syscall.SIGTERM) != nil { // ssh puts the terminal right first
			cmd.Process.Kill()
		}
	})
	defer timer.Stop()
	err := cmd.Wait()
	if err != nil && late.Load() {
		return errNoAnswer
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

// noShell tells whether a login worked, and the script did not.
func noShell(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && !neverIn(err)
}

// neverIn tells whether ssh failed by itself, and has said why, or was stopped, as by Ctrl-C at its password prompt:
// that is -1, and a very large number on Windows. Up to 254 it is what ran there that failed.
func neverIn(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && (exit.ExitCode() < 0 || exit.ExitCode() >= exitCut)
}

// forLoginShell writes a program's path for a command that sshd gives to the login shell. On Windows that is cmd.exe,
// unless somebody chose PowerShell or a bash: they all agree on doubled backslashes, and on no quotes.
func forLoginShell(program string) string {
	if runtime.GOOS != "windows" {
		return "'" + program + "'"
	}
	program = strings.ReplaceAll(program, `\`, `\\`)
	if strings.ContainsAny(program, " &()") {
		return `"` + program + `"`
	}
	return program
}

// shellCommand runs a line that somebody typed, on this computer.
func shellCommand(ctx context.Context, line string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"[Console]::OutputEncoding = [Text.Encoding]::UTF8; "+line)
	}
	return exec.CommandContext(ctx, "sh", "-c", line)
}
