package main

// The machine's side of add.

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// receive answers add over the ssh login it came by: what it says is described there.
func receive(in io.Reader, out io.Writer) error {
	say := func(m addReply) error {
		b, _ := json.Marshal(m)
		_, err := out.Write(append(b, '\n'))
		return err
	}
	fail := func(err error) error { say(addReply{Error: err.Error()}); return err }

	r := bufio.NewReader(in)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return err
	}
	var req addRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return fail(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fail(err)
	}
	sshd, first, err := prepare(home, req)
	if err != nil {
		return fail(err)
	}
	if err := say(first); err != nil {
		return err
	}
	next, err := r.ReadBytes('\n')
	held, sent, rosterErr := readRosterLine(next)
	if err == nil && sent {
		next, err = r.ReadBytes('\n')
	}
	if err != nil || string(next) != "go\n" {
		return errors.New("the other side stopped before the service was started")
	}
	if err := cmp.Or(rosterErr, startOver(dirIn(home), first.ID, req.Key, held)); err != nil {
		return fail(err)
	}
	note, after, err := begin(home, sshd, first.User, req.Mode)
	if err != nil {
		return fail(err)
	}
	if err := say(addReply{Note: note}); err != nil {
		return err
	}
	io.Copy(io.Discard, r) // until the other side has tried it
	if dir := dirIn(home); hasSwitch(dir) {
		return setSwitch(dir, after)
	}
	return nil
}

// prepare makes the machine's keys. Nobody is let in and nothing is started yet: the other side may still stop.
func prepare(home string, req addRequest) (sshd string, reply addReply, err error) {
	dir := dirIn(home)
	if throughRelay(os.Getenv("SSH_CONNECTION"), ownPort(dir)) {
		return "", reply, errors.New("this login came through the relay; a computer can only be added from the machine's own network")
	}
	if req.Mode == "switch" && runtime.GOOS != "linux" {
		return "", reply, errors.New("--switch is for Linux machines so far")
	}
	if err := services.ready(); err != nil {
		return "", reply, err
	}
	if _, err := plainKey(req.Key); err != nil {
		return "", reply, err
	}
	name, err := userName()
	if err != nil {
		return "", reply, err
	}
	if name, err = writeUser(name); err != nil {
		return "", reply, err
	}
	if sshd, err = needSSHD(dir); err != nil {
		return "", reply, err
	}
	relay, err := checkRelayURL(req.Relay)
	if err != nil {
		return "", reply, err
	}
	if err := canReach(relay); err != nil {
		return "", reply, fmt.Errorf("that machine cannot reach the relay: %w", err)
	}
	key, err := setupMachine(relay)
	if err != nil {
		return "", reply, err
	}
	hostKey, err := ensureHostKey(dir)
	if err != nil {
		return "", reply, err
	}
	reply = addReply{ID: machineID(key), HostKey: hostKey, User: name}
	if req.Group != "" {
		reply.Proof, err = proveOwner(key, relay, req.Group, req.TS)
	}
	return sshd, reply, err
}

// begin starts the services. A machine with a switch is opened for add to try it, and after is what to set it to then.
func begin(home, sshd, userName, mode string) (note string, after switchState, err error) {
	dir := dirIn(home)
	port, err := pickPort(dir)
	if err != nil {
		return "", after, err
	}
	if after, err = applyMode(dir, mode); err != nil {
		return "", after, err
	}
	if err := startOwnSSHD(home, sshd, port); err != nil {
		return "", after, err
	}
	note = services.whenLoggedOut(readUser(userName))
	if hasSwitch(dir) {
		now := time.Now().Round(0)
		if err := setSwitch(dir, switchState{Opened: now, Until: now.Add(tryOpen)}); err != nil {
			return "", after, err
		}
		note = strings.TrimSpace("To let you in, someone there has to open it:\n\n  ~/.nlink/bin/nlink open\n\n" + note)
	}
	return note, after, nil
}

// applyMode gives the machine a switch, takes it away, or leaves it. It returns how the switch was, to go back to.
func applyMode(dir, mode string) (switchState, error) {
	s, err := loadSwitch(dir)
	if err != nil || !s.openAt(time.Now()) {
		s = switchState{}
	}
	switch mode {
	case "":
		return s, nil
	case "switch":
		return s, saveSwitch(dir, s)
	case "always":
		if err := os.Remove(switchPath(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return s, err
		}
		return switchState{}, nil
	}
	return s, fmt.Errorf("unknown mode %q", mode)
}

// canReach asks for any answer at all; without a token the relay's is a refusal.
func canReach(relay string) error {
	res, err := (&http.Client{Timeout: 15 * time.Second}).Get(relay + "/")
	if err != nil {
		return err
	}
	return res.Body.Close()
}

// throughRelay tells whether a login arrived at our own sshd, which only the relay leads to.
func throughRelay(sshConnection string, port int) bool {
	f := strings.Fields(sshConnection)
	return len(f) == 4 && port != 0 && f[2] == "127.0.0.1" && f[3] == strconv.Itoa(port)
}

// allowKey lets one public key log in, keeping those that may already.
func allowKey(dir, line string) error {
	key, err := plainKey(line)
	if err != nil {
		return err
	}
	return changeKeys(dir, func(lines []string) ([]string, error) {
		for _, l := range lines {
			if k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(l)); err == nil && string(k.Marshal()) == string(key.Marshal()) {
				return lines, nil
			}
		}
		return append(lines, strings.TrimSpace(line)), nil
	})
}
