package main

// Invitations: letting in someone who is not on the machine's network, such as an agent.
//
// An invitation carries a key that sshd accepts for one thing, handing over the guest's own key, once and soon; and a
// key that makes the relay pass its holder to this machine only, until the invitation ends. Keys are exchanged inside
// ssh, against the host key in it. The guest is given a code, and fetches the invitation from the relay, which cannot
// read or change it (code.go).

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	inviteEnv    = "NLINK_INVITE"
	guestGroup   = "guest" // what a guest signs as, in place of an account
	redeemWithin = time.Hour
	longestGuest = 90 * 24 * time.Hour
)

type invitation struct {
	Relay   string    `json:"relay"`
	Name    string    `json:"name"` // what the owner calls the machine
	ID      string    `json:"id"`
	User    string    `json:"user"`
	HostKey string    `json:"hostKey"`
	Pass    []byte    `json:"pass"` // seed of the key for the relay
	Once    []byte    `json:"once"` // seed of the ssh key that is good for redeeming
	Until   time.Time `json:"until"`
}

// guestPass is kept with a machine one was invited to.
type guestPass struct {
	Relay string    `json:"relay"`
	Pass  []byte    `json:"pass"`
	Until time.Time `json:"until"`
}

func (g *guestPass) config() config {
	return config{Relay: g.Relay, Group: guestGroup, key: ed25519.NewKeyFromSeed(g.Pass)}
}

func (i invitation) pass() config {
	return (&guestPass{Relay: i.Relay, Pass: i.Pass}).config()
}

func readInvitation(b []byte) (invitation, error) {
	var i invitation
	bad := errors.New("that invitation is damaged")
	if json.Unmarshal(b, &i) != nil {
		return i, bad
	}
	_, _, _, _, err := ssh.ParseAuthorizedKey([]byte(i.HostKey))
	if err != nil || len(i.Pass) != ed25519.SeedSize || len(i.Once) != ed25519.SeedSize ||
		!validID.MatchString(i.ID) || !validUser.MatchString(i.User) || checkName(i.Name) != nil {
		return i, bad
	}
	i.Relay, err = checkRelayURL(i.Relay)
	return i, err
}

// parseLength is time.ParseDuration with days.
func parseLength(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n > 1000 {
			return 0, fmt.Errorf("%q is not a length of time, such as 1h or 7d", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a length of time, such as 1h or 7d", s)
	}
	return d, nil
}

type guest struct {
	PC    string `json:"pc"`
	Name  string `json:"name"`
	Until int64  `json:"until"` // milliseconds
}

func ownMachine(name string) (config, machine, error) {
	c, err := loadOwnerConfig()
	if err != nil {
		return c, machine{}, err
	}
	all, err := loadMachines()
	if err != nil {
		return c, machine{}, err
	}
	m, ok := all[name]
	if !ok || m.Guest != nil || m.HostKey == "" {
		return c, m, fmt.Errorf("%s is not a machine you added from this computer: see  nlink list", name)
	}
	return c, m, nil
}

// askGuest runs  nlink guest  under whatever login shell the machine has.
const askGuest = `exec sh -c 'exec "$HOME/.nlink/bin/nlink" guest'`

// askMachine runs  nlink guest  there, over an ordinary login.
func askMachine(name string, m machine, r guestRequest) error {
	b, _ := json.Marshal(r)
	out, said, runErr := runThere(name, m, askGuest, runGuest, string(b))
	io.WriteString(os.Stderr, said)
	if _, err := readAnswer([]byte(out)); err != nil {
		if errors.Is(runErr, errNoAnswer) {
			return fmt.Errorf("%s: %w", name, runErr)
		}
		if runErr != nil && out == "" {
			return fmt.Errorf("%s: %w (closed, or its nlink is older than this one:  nlink add  renews it)", name, runErr)
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

type inviteOptions struct {
	machine, guest   string
	length           time.Duration
	command, welcome string
}

func parseInvite(args []string) (inviteOptions, error) {
	var o inviteOptions
	how := errors.New("usage: nlink invite MACHINE [--name GUEST] [--for 1h] [--command COMMAND] [--welcome COMMAND]")
	fs := newFlags("invite")
	fs.StringVar(&o.guest, "name", "guest", "what to call the guest")
	length := fs.String("for", "1h", "how long they may come in, such as 1h or 7d")
	fs.StringVar(&o.command, "command", "", "the only command they may run")
	fs.StringVar(&o.welcome, "welcome", "", "a command that is run on the machine when they join, to show them what it prints")
	if len(args) == 0 {
		return o, how
	}
	o.machine = args[0]
	if err := fs.Parse(args[1:]); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, how
	}
	if !validName.MatchString(o.guest) {
		return o, badName(o.guest)
	}
	var err error
	if o.length, err = parseLength(*length); err != nil {
		return o, err
	}
	if o.length < time.Minute || o.length > longestGuest {
		return o, errors.New("an invitation can last for 1m to 90d")
	}
	return o, nil
}

// invite writes the line for the guest to out, and what the owner should know about it to say.
func invite(ctx context.Context, args []string, out, say io.Writer) error {
	o, err := parseInvite(args)
	if err != nil {
		return err
	}
	c, m, err := ownMachine(o.machine)
	if err != nil {
		return err
	}
	now := time.Now()
	i := invitation{Relay: c.Relay, Name: o.machine, ID: m.ID, User: m.User, HostKey: m.HostKey,
		Pass: make([]byte, ed25519.SeedSize), Once: make([]byte, ed25519.SeedSize), Until: now.Add(o.length).Round(time.Second)}
	rand.Read(i.Pass)
	rand.Read(i.Once)
	once, err := ssh.NewPublicKey(ed25519.NewKeyFromSeed(i.Once).Public())
	if err != nil {
		return err
	}
	pc := machineID(ed25519.NewKeyFromSeed(i.Pass))
	q := url.Values{"id": {m.ID}, "pc": {pc}, "name": {o.guest}, "until": {strconv.FormatInt(i.Until.UnixMilli(), 10)}}
	if err := c.call(ctx, http.MethodPut, "/guest?"+q.Encode(), nil, nil); err != nil {
		return err
	}
	takeBack := func() { // also after Ctrl-C, or the name stays taken
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		c.call(ctx, http.MethodDelete, "/guest?"+url.Values{"id": {m.ID}, "pc": {pc}}.Encode(), nil, nil)
	}
	redeemBy := now.Add(min(redeemWithin, o.length)).Round(time.Second)
	err = askMachine(o.machine, m, guestRequest{Do: "add", Name: o.guest, Until: i.Until, Redeem: redeemBy,
		Once: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(once))), Command: o.command, Welcome: o.welcome})
	if err != nil {
		takeBack()
		return err
	}
	code := newCode()
	if err := c.leave(ctx, code, i, redeemBy); err != nil {
		takeBack()
		askMachine(o.machine, m, guestRequest{Do: "remove", Name: o.guest})
		return err
	}
	tellInvitation(ctx, c, o, i, code, redeemBy, out, say)
	return nil
}

func tellInvitation(ctx context.Context, c config, o inviteOptions, i invitation, code string, redeemBy time.Time, out, say io.Writer) {
	may := readUser(i.User)
	if o.command != "" {
		may = "that one command"
	}
	fmt.Fprintf(say, "%s can log in to %s as %s until %s, and do there what %v can.\n"+
		"Whoever has this first gets in. It works once, until %s:\n\n",
		o.guest, o.machine, readUser(i.User), shown(i.Until), may, redeemBy.Local().Format("15:04"))
	if c.givesProgram(ctx, "/join") {
		fmt.Fprintf(out, "curl -fsSL %s/join | sh -s -- %s\n", c.Relay, code)
		fmt.Fprint(say, "\nThey run that on Linux, a Mac or in Git Bash; it brings nlink along.")
		if c.givesProgram(ctx, "/join.ps1") {
			fmt.Fprintf(say, "\nIn PowerShell on Windows, this instead:\n\n"+`iex "& { $(irm %s/join.ps1) } %s"`+"\n\n", c.Relay, code)
		} else {
			fmt.Fprint(say, "\n")
		}
		fmt.Fprint(say, "With nlink there already:  "+joinCommand(c.Relay, code)+"\n")
	} else {
		fmt.Fprintln(out, joinCommand(c.Relay, code))
		fmt.Fprint(say, "\nThey run that; they need nlink first.\n")
	}
	fmt.Fprintf(say, "To take it back:  nlink guests %s forget %s\n", o.machine, o.guest)
}

func joinCommand(relay, code string) string {
	if relay == hostedRelay {
		return "nlink join " + code
	}
	return "nlink join " + code + " --relay " + relay
}

// givesProgram tells whether the relay hands out nlink: one deployed without  go run ./release relay  does not.
func (c config) givesProgram(ctx context.Context, script string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Relay+script, nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	start := make([]byte, 1)
	_, err = io.ReadFull(res.Body, start)
	return err == nil && res.StatusCode == http.StatusOK && string(start) == "#"
}

func guests(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 1 && !(len(args) == 3 && args[1] == "forget") {
		return errors.New("usage: nlink guests MACHINE [forget GUEST]")
	}
	c, m, err := ownMachine(args[0])
	if err != nil {
		return err
	}
	var all []guest
	if err := c.call(ctx, http.MethodGet, "/guests?id="+m.ID, nil, &all); err != nil {
		return err
	}
	if len(args) == 1 {
		for _, g := range all {
			fmt.Fprintf(out, "%-20s until %s\n", g.Name, shown(time.UnixMilli(g.Until)))
		}
		return nil
	}
	i := slices.IndexFunc(all, func(g guest) bool { return g.Name == args[2] })
	if i >= 0 { // first here: this is what shuts them out at once
		q := url.Values{"id": {m.ID}, "pc": {all[i].PC}}
		if err := c.call(ctx, http.MethodDelete, "/guest?"+q.Encode(), nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s can no longer reach %s, and their connections are cut\n", args[2], args[0])
	}
	if err := askMachine(args[0], m, guestRequest{Do: "remove", Name: args[2]}); err != nil {
		return fmt.Errorf("their key is still on the machine, though the relay lets them no further: %w", err)
	}
	if i < 0 {
		fmt.Fprintf(out, "%s was not at the relay; their key is off %s\n", args[2], args[0])
	}
	return nil
}
