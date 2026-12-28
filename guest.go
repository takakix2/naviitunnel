package main

// The machine's side of an invitation: who may come in, until when, and to do what. See invite.go.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type guestRequest struct {
	Do      string    `json:"do"` // "add" or "remove"
	Name    string    `json:"name"`
	Once    string    `json:"once,omitempty"` // the public half
	Redeem  time.Time `json:"redeem,omitzero"`
	Until   time.Time `json:"until,omitzero"`
	Command string    `json:"command,omitempty"`
	Welcome string    `json:"welcome,omitempty"` // a command; join shows what it prints
}

type guestReply struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Note  string `json:"note,omitempty"` // for the guest to read, once let in
}

var validInvite = regexp.MustCompile(`^[0-9a-f]{16}$`)

func invitePath(dir, number string) string { return filepath.Join(dir, "invite-"+number+".json") }

// changeKeys rewrites authorized_keys, one program at a time: add and several guests may be at it at once.
func changeKeys(dir string, change func(lines []string) ([]string, error)) error {
	lock := filepath.Join(dir, "authorized_keys.lock")
	for tries := 0; ; tries++ {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			break
		}
		if st, serr := os.Stat(lock); serr == nil && time.Since(st.ModTime()) > 30*time.Second {
			os.Remove(lock) // left by a program that was killed
			continue
		}
		if tries > 100 {
			return fmt.Errorf("authorized_keys is busy: %w", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	defer os.Remove(lock)
	path := filepath.Join(dir, "authorized_keys")
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var lines []string
	if s := strings.TrimRight(string(b), "\n"); s != "" {
		lines = strings.Split(s, "\n")
	}
	if lines, err = change(lines); err != nil {
		return err
	}
	return writePrivate(path, []byte(strings.Join(lines, "\n")+"\n"))
}

// keyLine is an authorized_keys line that ends by itself. sshd reads the time as the machine's own.
func keyLine(key ssh.PublicKey, comment string, until time.Time, command string) string {
	options := `expiry-time="` + until.Local().Format("20060102150405") + `"`
	if command != "" {
		options = `restrict,` + options + `,command="` + strings.ReplaceAll(command, `"`, `\"`) + `"`
	}
	return options + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + " " + comment
}

func commentIs(line string, comments ...string) bool {
	_, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	return err == nil && slices.Contains(comments, comment)
}

func plainKey(line string) (ssh.PublicKey, error) {
	k, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || len(rest) > 0 {
		return nil, errors.New("that is not one plain ssh public key")
	}
	return k, nil
}

// guestCommand is the machine's side of invite, and of taking an invitation back. self is this program's path.
func guestCommand(dir, self string, in io.Reader) error {
	var r guestRequest
	if err := json.NewDecoder(io.LimitReader(in, 64<<10)).Decode(&r); err != nil {
		return err
	}
	if !validName.MatchString(r.Name) {
		return errors.New("bad name")
	}
	switch r.Do {
	case "add":
		once, err := plainKey(r.Once)
		if err != nil {
			return err
		}
		if strings.ContainsAny(r.Command+r.Welcome, "\r\n\x00") || strings.HasSuffix(r.Command, `\`) {
			return errors.New("the command must be one line")
		}
		random := make([]byte, 8)
		if _, err := rand.Read(random); err != nil {
			return err
		}
		number := hex.EncodeToString(random)
		b, _ := json.Marshal(r)
		if err := writePrivate(invitePath(dir, number), b); err != nil {
			return err
		}
		return changeKeys(dir, func(lines []string) ([]string, error) {
			return append(lines, keyLine(once, "invite:"+r.Name, r.Redeem, "'"+self+"' redeem "+number)), nil
		})
	case "remove":
		return removeGuest(dir, r.Name)
	}
	return errors.New("bad request")
}

func removeGuest(dir, name string) error {
	open, _ := filepath.Glob(filepath.Join(dir, "invite-*.json"))
	for _, path := range open {
		var r guestRequest
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &r) == nil && r.Name == name {
			os.Remove(path)
		}
	}
	return changeKeys(dir, func(lines []string) ([]string, error) {
		return slices.DeleteFunc(lines, func(l string) bool { return commentIs(l, "invite:"+name, "guest:"+name) }), nil
	})
}

var errUsed = errors.New("this invitation was used already, or was taken back")

// redeem is all that an invitation's key can do: put the guest's own key in its place.
// It returns the command whose output is to greet the guest, if there is one.
func redeem(dir, number string, in io.Reader, now time.Time) (welcome string, err error) {
	if !validInvite.MatchString(number) {
		return "", errUsed
	}
	b, err := io.ReadAll(io.LimitReader(in, 4096))
	if err != nil {
		return "", err
	}
	key, err := plainKey(string(b))
	if err != nil {
		return "", err
	}
	var r guestRequest
	err = changeKeys(dir, func(lines []string) ([]string, error) {
		path := invitePath(dir, number)
		if b, err := os.ReadFile(path); err != nil || json.Unmarshal(b, &r) != nil {
			return nil, errUsed
		}
		if !now.Before(r.Redeem) {
			return nil, errors.New("this invitation is too old")
		}
		if err := os.Remove(path); err != nil { // before the key is let in: never twice
			return nil, err
		}
		lines = slices.DeleteFunc(lines, func(l string) bool { return commentIs(l, "invite:"+r.Name) })
		return append(lines, keyLine(key, "guest:"+r.Name, r.Until, r.Command)), nil
	})
	if err != nil {
		return "", err
	}
	return r.Welcome, nil
}

// askForNote is what join runs instead of "redeem" if it can show a note. A welcome may count as read once it ran.
const askForNote = "redeem note"

// greet runs a welcome. The guest is in already, so whatever goes wrong here only leaves the note out.
func greet(command string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output()
	if len(out) > 32<<10 {
		out = out[:32<<10]
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(out), ""))
}

func answer(out io.Writer, note string, err error) error {
	r := guestReply{OK: err == nil, Note: note}
	if err != nil {
		r.Error = err.Error()
	}
	return json.NewEncoder(out).Encode(r)
}

// readAnswer finds the reply among whatever a login shell printed.
func readAnswer(out []byte) (note string, err error) {
	for line := range bytes.Lines(out) {
		var r guestReply
		if json.Unmarshal(line, &r) == nil && (r.OK || r.Error != "") {
			if r.OK {
				return r.Note, nil
			}
			return "", errors.New(r.Error)
		}
	}
	return "", errors.New("it gave no answer that this program knows")
}

// guestSide is  nlink guest , which invite runs here, and  nlink redeem , which an invitation's key runs.
func guestSide(args []string) error {
	dir, err := linkDir()
	if err != nil {
		return err
	}
	if args[0] == "guest" {
		return answer(os.Stdout, "", guestCommand(dir, programPath(dir), os.Stdin))
	}
	number := ""
	if len(args) == 2 {
		number = args[1]
	}
	welcome, err := redeem(dir, number, os.Stdin, time.Now())
	if err != nil || welcome == "" || os.Getenv("SSH_ORIGINAL_COMMAND") != askForNote {
		return answer(os.Stdout, "", err)
	}
	return answer(os.Stdout, greet(welcome), nil)
}
