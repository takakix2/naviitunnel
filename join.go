package main

// Accepting an invitation, and logging in where there may be no ssh program.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

func guestKeyPath(name string) (string, error) {
	dir, err := stateDir()
	return filepath.Join(dir, "guest-"+name), err
}

// joinArgs finds the code, the relay that has the invitation, and the name for the machine if one was chosen.
func joinArgs(args []string) (code, relay, name string, sure bool, err error) {
	code = os.Getenv(inviteEnv)
	if len(args) > 0 && args[0] == "-" {
		b, err := io.ReadAll(io.LimitReader(lineReader{os.Stdin}, 4096))
		if err != nil {
			return "", "", "", false, err
		}
		code, args = string(b), args[1:]
	} else if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		code, args = args[0], args[1:]
	}
	fs := newFlags("join")
	fs.StringVar(&name, "name", "", "what you will call the machine")
	fs.StringVar(&relay, "relay", "", "the relay it is for")
	fs.BoolVar(&sure, "yes", false, "for a group, and to be logged in to: do not ask")
	if err := fs.Parse(args); err != nil {
		return "", "", "", false, err
	}
	if code == "" || fs.NArg() > 0 {
		return "", "", "", false, errors.New("usage: nlink join CODE [--name NAME] [--relay URL]   (- reads it from stdin; or set " + inviteEnv + ")")
	}
	return code, relay, name, sure, nil
}

var (
	errInvitationOver = errors.New("your invitation is over, or was taken back. Ask for a new one")
	errInvitationUsed = errors.New("this invitation has been used already. Ask for a new one; and if it was not you who used it, tell whoever sent it")
)

// notAccepted says why the machine did not take the invitation. Its key is good for one login: once that is done, sshd
// knows it no more, and ssh has no error of its own for this, only the words.
func notAccepted(err error) error {
	switch {
	case errors.Is(err, errInvitationOver):
		return err
	case strings.Contains(err.Error(), "ssh: unable to authenticate"):
		return errInvitationUsed
	}
	return fmt.Errorf("the invitation was not accepted: %w", err)
}

// handOver redeems the invitation: the machine lets key in from now on. note is the welcome there, if there is one.
func handOver(ctx context.Context, name string, m machine, once, key ed25519.PrivateKey) (note string, err error) {
	pub, err := ssh.NewPublicKey(key.Public())
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	_, err = runOver(ctx, name, m, once, askForNote, bytes.NewReader(ssh.MarshalAuthorizedKey(pub)), &out, io.Discard)
	if err == nil {
		note, err = readAnswer(out.Bytes())
	}
	if err != nil {
		// The answer may have been lost on the way, with our key let in.
		if code, again := runOver(ctx, name, m, key, "exit 0", strings.NewReader(""), io.Discard, io.Discard); again != nil || code != 0 {
			return "", notAccepted(err)
		}
	}
	return note, nil
}

func join(ctx context.Context, args []string, say io.Writer) error {
	code, relay, name, sure, err := joinArgs(args)
	if err != nil {
		return err
	}
	c, notLoggedIn := loggedIn()
	if relay == "" && notLoggedIn == nil {
		relay = c.Relay
	}
	text, err := fetchText(ctx, cmp.Or(relay, hostedRelay), code)
	if err != nil {
		return err
	}
	if t, ok := readTicket(text); ok {
		if notLoggedIn != nil {
			return errors.New("this is an invitation into a group: run  nlink login  first, and then this again")
		}
		return joinGroup(ctx, c, t, sure, os.Stdin, say)
	}
	if t, ok := readToAdd(text); ok {
		in := io.Reader(os.Stdin)
		if !sure && !term.IsTerminal(int(os.Stdin.Fd())) { // as in  curl | sh , where the script comes that way
			tty, err := os.Open("/dev/tty")
			if err != nil {
				return errors.New("there is no terminal to ask at whether this computer may be logged in to; if it may, add --yes")
			}
			defer tty.Close()
			in = tty
		}
		return becomeMachine(ctx, cmp.Or(relay, hostedRelay), code, t, sure, in, say)
	}
	i, err := readInvitation(text)
	if err != nil {
		return err
	}
	name, note, err := acceptInvitation(ctx, i, name)
	if err != nil {
		return err
	}
	fmt.Fprintf(say, "You can log in until %s:\n\n  %s %s [COMMAND...]\n", shown(i.Until), howToRun(), name)
	if note != "" {
		fmt.Fprintf(say, "\nFrom %s (the commands it names run there):\n\n%s\n", name, note)
	}
	return nil
}

// acceptInvitation makes this computer a guest of one machine, and returns what it is called here.
func acceptInvitation(ctx context.Context, i invitation, name string) (used, note string, err error) {
	name = cmp.Or(name, i.Name)
	if err := checkName(name); err != nil {
		return "", "", err
	}
	all, err := loadMachines()
	if err != nil {
		return "", "", err
	}
	if old, ok := all[name]; ok && (old.Guest == nil || old.ID != i.ID) {
		return "", "", fmt.Errorf("you have a machine called %s already: choose another with --name", name)
	}
	m := machine{ID: i.ID, User: i.User, HostKey: i.HostKey, Guest: &guestPass{Relay: i.Relay, Pass: i.Pass, Until: i.Until}}

	// The key ends with the invitation and opens one machine, and nobody may be there to type a passphrase.
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	path, err := guestKeyPath(name)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		return "", "", err
	}
	note, err = handOver(ctx, name, m, ed25519.NewKeyFromSeed(i.Once), key)
	if err != nil {
		return "", "", err
	}
	if err := writePrivate(path, pem.EncodeToMemory(block)); err != nil {
		return "", "", err
	}
	all[name] = m
	if err := saveMachines(all); err != nil {
		return "", "", err
	}
	return name, note, nil
}

// howToRun is "nlink" where typing that runs this program, and its whole path elsewhere.
func howToRun() string {
	self, err := os.Executable()
	if err != nil {
		return "nlink"
	}
	if found, err := exec.LookPath("nlink"); err == nil {
		a, aerr := os.Stat(found)
		b, berr := os.Stat(self)
		if aerr == nil && berr == nil && os.SameFile(a, b) {
			return "nlink"
		}
	}
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "windows" {
		// PowerShell and Git Bash both take it so, and neither takes the other's way to write a path with a space.
		if rel, err := filepath.Rel(home, self); err == nil && filepath.IsLocal(rel) && !strings.Contains(rel, " ") {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	if strings.Contains(self, " ") {
		return `"` + self + `"`
	}
	return self
}

// runOver runs one command there with the ssh that is built in. It returns the command's exit status.
func runOver(ctx context.Context, name string, m machine, key ed25519.PrivateKey, command string, in io.Reader, out, errOut io.Writer) (int, error) {
	hostKey, _, _, _, err := ssh.ParseAuthorizedKey([]byte(m.HostKey))
	if err != nil {
		return 0, err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return 0, err
	}
	ws, err := m.Guest.config().dialMachine(ctx, name, m.ID)
	if err != nil {
		return 0, err
	}
	defer ws.CloseNow()
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, chans, reqs, err := ssh.NewClientConn(conn, name, &ssh.ClientConfig{User: readUser(m.User),
		Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.FixedHostKey(hostKey),
		HostKeyAlgorithms: []string{hostKey.Type()}})
	if err != nil {
		return 0, fmt.Errorf("logging in: %w", err)
	}
	conn.SetDeadline(time.Time{})
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return 0, err
	}
	defer session.Close()
	session.Stdout, session.Stderr = out, errOut
	feed, err := session.StdinPipe() // not Stdin: Run would wait for the end of a terminal's input
	if err != nil {
		return 0, err
	}
	go func() { io.Copy(feed, in); feed.Close() }()
	err = session.Run(command)
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		return exit.ExitStatus(), nil
	}
	return 0, err
}

// enterAsGuest is enter where there may be no ssh program, as in an agent's sandbox. A shell needs the program.
func enterAsGuest(ctx context.Context, name string, m machine, args []string) (handled bool, err error) {
	if !time.Now().Before(m.Guest.Until) {
		return true, fmt.Errorf("the invitation to %s ended at %s", name, shown(m.Guest.Until))
	}
	if _, err := exec.LookPath("ssh"); err == nil {
		return false, nil
	}
	if len(args) == 0 {
		return true, fmt.Errorf("there is no ssh program here: give a command, such as  nlink %s uptime", name)
	}
	if strings.HasPrefix(args[0], "-") {
		return true, fmt.Errorf("there is no ssh program here to take the option %s", args[0])
	}
	path, err := guestKeyPath(name)
	if err != nil {
		return true, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return true, err
	}
	raw, err := ssh.ParseRawPrivateKey(b)
	if err != nil {
		return true, err
	}
	key, ok := raw.(*ed25519.PrivateKey)
	if !ok {
		return true, fmt.Errorf("%s is not an Ed25519 key", path)
	}
	code, err := runOver(ctx, name, m, *key, strings.Join(args, " "), os.Stdin, os.Stdout, os.Stderr)
	if err == nil && code != 0 {
		os.Exit(code)
	}
	return true, err
}

// leave drops a machine one was invited to. It tells whether name was one.
func leave(name string) (bool, error) {
	all, err := loadMachines()
	if err != nil || all[name].Guest == nil {
		return false, err
	}
	path, err := guestKeyPath(name)
	if err != nil {
		return true, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return true, err
	}
	delete(all, name)
	return true, saveMachines(all)
}
