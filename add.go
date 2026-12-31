package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Adding a machine takes one ssh connection on the local network. That the owner can already log in there is the
// permission; everything that is trusted later (ssh keys both ways, the machine's id) is exchanged inside it, and
// nothing of it comes from the relay.
//
//	here                                     there
//	                                    ◀──  banner: system, architecture, host name (from bootstrap)
//	size, then the program              ──▶  saved, then run as  nlink receive
//	                                    ◀──  savedLine. Not before it: a Mac's head takes more than it was asked for
//	addRequest                          ──▶
//	                                    ◀──  addReply: id, host key, user
//	(enrolled at the relay)  "roster "… ──▶  only in a group of several: whom to let in
//	                         "go"       ──▶  the service starts
//	                                    ◀──  addReply: done
//	(one login through the relay, as a check)
//	end of input                        ──▶  a machine with a switch closes again

const (
	bannerPrefix = "nlink-machine: "
	savedLine    = "nlink-saved"
)

// bootstrap runs under whatever login shell the machine has, so it is one single-quoted word for sh.
const bootstrap = `sh -c 'echo "` + bannerPrefix + `$(uname -s) $(uname -m) $(uname -n)"; read n || exit 1; ` +
	`umask 077; d="$HOME/.nlink/bin"; mkdir -p "$d" && head -c "$n" > "$d/.new" && ` +
	`[ "$(wc -c < "$d/.new")" -eq "$n" ] && chmod 755 "$d/.new" && mv -f "$d/.new" "$d/nlink" && echo "` + savedLine + `" && ` +
	`exec "$d/nlink" receive'`

type addRequest struct {
	Relay string `json:"relay"`
	Key   string `json:"key"`            // the ssh public key to let in
	Mode  string `json:"mode,omitempty"` // "switch" or "always"; empty leaves it as it is, or "always" if new
	// After a login: the machine is asked to sign that this group may have it, with this computer's time.
	Group string `json:"group,omitempty"`
	TS    int64  `json:"ts,omitempty"`
}

type addReply struct {
	ID      string    `json:"id,omitempty"`
	HostKey string    `json:"hostKey,omitempty"`
	User    string    `json:"user,omitempty"`
	Proof   *ownProof `json:"proof,omitempty"`
	Note    string    `json:"note,omitempty"`
	Error   string    `json:"error,omitempty"`
}

type addOptions struct {
	dest string // as ssh takes it
	port int
	name string
	mode string // as in addRequest
	bin  string
}

func parseAdd(args []string) (addOptions, error) {
	var o addOptions
	fs := newFlags("add")
	fs.StringVar(&o.name, "name", "", "what you will call it (its host name, if not given)")
	fs.IntVar(&o.port, "p", 22, "the port of its ssh on the local network")
	withSwitch := fs.Bool("switch", false, "closed until someone opens it on the machine itself")
	always := fs.Bool("always", false, "reachable all the time (this is so for a new machine, if neither is given)")
	fs.StringVar(&o.bin, "bin", "", "the nlink program for that machine, if it is not next to this one")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	o.dest = fs.Arg(0)
	if fs.NArg() > 0 { // flags may follow the destination too
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return o, err
		}
	}
	if strings.HasPrefix(o.dest, "-") || fs.NArg() > 0 {
		return o, errors.New("usage: nlink add [[USER@]ADDRESS] [--name NAME] [-p PORT] [--switch | --always]\n" +
			"USER and ADDRESS are the machine's, as in  ssh USER@ADDRESS. Without them it prints a line to run on the machine")
	}
	switch {
	case *withSwitch && *always:
		return o, errors.New("--switch and --always are opposites")
	case *withSwitch:
		o.mode = "switch"
	case *always:
		o.mode = "always"
	}
	if o.name != "" {
		return o, checkName(o.name)
	}
	return o, nil
}

func add(ctx context.Context, args []string) error {
	o, err := parseAdd(args)
	if err != nil {
		return err
	}
	c, err := loadOwnerConfig()
	if err != nil {
		return err
	}
	pub, err := ensureLoginKey()
	if err != nil {
		return err
	}

	step := func(step string) {
		if step == stepChecking {
			fmt.Fprintln(stderr, "Checking the connection...")
		}
	}
	var used, note string
	if o.dest == "" {
		used, note, err = addByCode(ctx, c, pub, o, os.Stderr, step, func(code string) { tellAddCode(ctx, c, code, stderr) })
	} else {
		used, note, err = addMachine(ctx, c, pub, o, os.Stderr, step)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Added %s. Connect from anywhere with:\n\n  nlink %s\n", used, used)
	if note != "" {
		fmt.Fprintf(stdout, "\n%s\n", note)
	}
	return nil
}

// What addMachine is doing.
const (
	stepConnecting = "connecting"
	stepWaiting    = "waiting" // for somebody to run the line on the machine
	stepInstalling = "installing"
	stepChecking   = "checking"
)

// addMachine puts nlink on a machine, and returns as addOver does. What ssh has to say goes to errOut.
func addMachine(ctx context.Context, c config, pub string, o addOptions, errOut io.Writer, step func(string)) (used, note string, err error) {
	// ssh asks about an unknown host and for passwords itself: at the terminal, or as sshEnv says.
	cmd := exec.CommandContext(ctx, "ssh", "-T", "-p", strconv.Itoa(o.port), o.dest, bootstrap)
	cmd.Env = append(os.Environ(), sshEnv...)
	cmd.Stderr = errOut
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	step(stepConnecting)
	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	used, note, err = addOver(ctx, c, o.name, addRequest{Relay: c.Relay, Key: pub, Mode: o.mode}, in, out,
		func(system, arch string) ([]byte, error) {
			step(stepInstalling)
			return programFor(system, arch, o.bin)
		})
	if err == nil {
		step(stepChecking)
		err = tryIt(ctx, c, used, errOut)
	}
	in.Close()
	werr := cmd.Wait()
	if err == nil {
		err = werr
	} else if errors.Is(err, errNoShell) && (ctx.Err() != nil || neverIn(werr)) {
		err = errNoLogin
	}
	if err != nil {
		return "", "", fmt.Errorf("could not add %s: %w", o.dest, err)
	}
	return used, note, nil
}

// tryIt logs in through the relay once.
func tryIt(ctx context.Context, c config, name string, errOut io.Writer) error {
	all, err := loadMachines()
	if err != nil {
		return err
	}
	if err := waitUntilReachable(ctx, c, name, all[name].ID); err != nil {
		return fmt.Errorf("installed, but the connection check failed: %w", err)
	}
	check, err := sshTo(name, all[name], "exit 0")
	if err != nil {
		return err
	}
	check.Stdin, check.Stdout, check.Stderr = nil, nil, errOut // stdout is whatever its login shell prints
	if err := check.Run(); err != nil {
		return fmt.Errorf("installed, but logging in failed: %w", err)
	}
	return nil
}

var (
	errNoLogin = errors.New("could not log in there")
	errNoShell = errors.New("it has no sh. A machine with Windows is added with  nlink add --name NAME")
)

// readBanner waits for the line that bootstrap prints first.
func readBanner(r *bufio.Reader) (system, arch, host string, err error) {
	for { // a login shell may print things of its own first
		line, err := r.ReadString('\n')
		if err != nil {
			return "", "", "", errNoShell
		}
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), bannerPrefix); ok {
			if f := strings.Fields(rest); len(f) == 3 {
				system, arch, host = f[0], f[1], f[2]
			}
			return system, arch, host, nil
		}
	}
}

// sendProgram gives bootstrap the program to save and run.
func sendProgram(in io.Writer, program []byte) error {
	if _, err := fmt.Fprintf(in, "%d\n", len(program)); err != nil {
		return err
	}
	if _, err := in.Write(program); err != nil {
		return fmt.Errorf("sending the program: %w", err)
	}
	return nil
}

func waitForLine(r *bufio.Reader, want string) error {
	for {
		line, err := r.ReadString('\n')
		if strings.TrimSpace(line) == want {
			return nil
		}
		if err != nil {
			return errors.New("it stopped answering")
		}
	}
}

func readReply(r *bufio.Reader) (addReply, error) {
	var m addReply
	line, err := r.ReadBytes('\n')
	if err != nil {
		return m, errors.New("it stopped answering")
	}
	if err := json.Unmarshal(line, &m); err != nil {
		return m, fmt.Errorf("unexpected reply: %q", line)
	}
	if m.Error != "" {
		return m, errors.New(m.Error)
	}
	return m, nil
}

// addOver is this side of the exchange. It returns the name the machine was given, and what is left to do there by hand.
func addOver(ctx context.Context, c config, name string, request addRequest, in io.Writer, out io.Reader, program func(system, arch string) ([]byte, error)) (string, string, error) {
	g, err := groupToAddTo(ctx, c)
	if err != nil {
		return "", "", err
	}
	r := bufio.NewReader(out)
	system, arch, host, err := readBanner(r)
	if err != nil {
		return "", "", err
	}
	if programNames[system] == "" {
		return "", "", fmt.Errorf("it runs %q; only Linux machines and Macs can be added over ssh", system)
	}
	if name, err = nameFor(name, host); err != nil {
		return "", "", err
	}
	b, err := program(system, arch)
	if err != nil {
		return "", "", err
	}
	if err := sendProgram(in, b); err != nil {
		return "", "", err
	}
	if err := waitForLine(r, savedLine); err != nil {
		return "", "", err
	}
	if c.Group != "" { // the time is taken now: sending the program may take long
		request.Group, request.TS = c.Group, time.Now().Unix()
	}
	req, _ := json.Marshal(request)
	if _, err := in.Write(append(req, '\n')); err != nil {
		return "", "", err
	}
	got, err := readReply(r)
	if err != nil {
		return "", "", err
	}
	if err := takeIn(ctx, c, g, name, got, in); err != nil {
		return "", "", err
	}
	if _, err := io.WriteString(in, "go\n"); err != nil {
		return "", "", err
	}
	last, err := readReply(r)
	return name, last.Note, err
}

// groupToAddTo returns nil without a login, and an error for whoever may not add machines.
func groupToAddTo(ctx context.Context, c config) (*group, error) {
	if c.Group == "" {
		return nil, nil
	}
	g, err := openGroup(ctx, c)
	if err == nil {
		err = g.mayManage()
	}
	return g, err
}

// nameFor is the name that was chosen, or else one made from the machine's host name.
func nameFor(chosen, host string) (string, error) {
	if chosen != "" {
		return chosen, nil
	}
	name, _, _ := strings.Cut(strings.ToLower(host), ".")
	if err := checkName(name); err != nil {
		return "", fmt.Errorf("%w; choose one with --name", err)
	}
	return name, nil
}

// takeIn makes the machine that answered so one of ours, and writes the roster it is to go by to roster. g is nil
// without a login. It is enrolled before it starts to wait: a machine the relay does not know tries again only rarely.
func takeIn(ctx context.Context, c config, g *group, name string, got addReply, roster io.Writer) error {
	if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(got.HostKey)); err != nil || !validUser.MatchString(got.User) {
		return errNoUser
	}
	all, err := loadMachines()
	if err != nil {
		return err
	}
	if old, ok := all[name]; ok && old.ID != got.ID {
		return fmt.Errorf("%s is already another machine; choose another with --name", name)
	}
	if c.Group != "" && got.Proof == nil {
		return errors.New("unexpected reply: the machine signed no proof")
	}
	m := machine{ID: got.ID, User: got.User, HostKey: got.HostKey}
	if err := enrollMachine(ctx, c, name, m, got.Proof); err != nil {
		return err
	}
	if g == nil {
		return nil
	}
	return g.sendRoster(ctx, name, m, roster)
}

var validUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\$?$`)

// programNames has the systems a machine can run, as uname -s and as our files call them.
var programNames = map[string]string{"Linux": "linux", "Darwin": "mac"}

// programFor returns the nlink program to run on a machine, given what its uname -s and uname -m say.
func programFor(system, uname, path string) ([]byte, error) {
	arch := map[string]string{"x86_64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[uname]
	if path == "" {
		if arch == "" {
			return nil, fmt.Errorf("there is no nlink for %s; build one and pass it with --bin", uname)
		}
		self, err := os.Executable()
		if err != nil {
			return nil, err
		}
		if real, err := filepath.EvalSymlinks(self); err == nil { // a link on the PATH has no neighbours
			self = real
		}
		path = self
		if !strings.EqualFold(system, runtime.GOOS) || runtime.GOARCH != arch {
			path = filepath.Join(filepath.Dir(self), "nlink-"+programNames[system]+"-"+arch)
		}
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%s is missing: ./build.sh makes it, or pass one with --bin", path)
	}
	return b, err
}
