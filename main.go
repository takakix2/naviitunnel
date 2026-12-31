// nlink reaches a machine at home over ssh, through a relay the user controls.
//
//	nlink add admin@192.168.1.20 --name home   once, on the machine's own network
//	nlink home                                 from anywhere
//
// The same program runs where the owner sits and on the machines.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	_ "golang.org/x/crypto/x509roots/fallback" // for machines with no CA certificates of their own
)

// What most people need. The rest is in usage.
const shortUsage = `Start:
  nlink config                             do the two below on a page in your browser
  nlink login                              add this computer to your account, in the browser
  nlink add --name home                    print a command; it adds the machine it is run on, and calls it home.
                                           For Windows, Mac and Linux
  nlink add USER@ADDRESS --name home       the same for a Linux machine or Mac you can ssh to on this network.
                                           USER and ADDRESS are the machine's, as in  ssh USER@ADDRESS:
                                           nlink add admin@192.168.1.20 --name home

Every day:
  nlink home                               log in there, from anywhere
  nlink home COMMAND                       run one command there
  nlink list                               your machines
  nlink usage                              what went through the relay this month

Let somebody in:
  nlink invite home --name alice --for 7d  print a command to send them
  nlink guests home                        who was invited
  nlink guests home forget alice           take them out

Work with others, on all your machines:
  nlink members invite bob                 let bob in with an account of his own
  nlink members                            who is in your group
  nlink members forget bob                 take him out

Stop:
  nlink forget home                        take a machine out
  nlink logout                             take this computer out of your account

nlink help all  shows every command.`

const usage = `usage, where you are:
  nlink config                             a page in the browser of this computer: log in, add machines, see them
  nlink login [<relay-url>]                add this computer to your account, in the browser (Google or Apple)
  nlink logout                             take this computer out of your account
  nlink setup <relay-url>                  for a relay of your own: save its URL (its token is read from stdin)
  nlink add [--name NAME]                  print a command; it adds the machine it is run on (Windows, Mac, Linux)
  nlink add [USER@]ADDRESS [--name NAME] [-p PORT] [--switch | --always]
                                           put it on a Linux machine or Mac you can ssh to on this network. USER and
                                           ADDRESS are the machine's, written as for ssh;
                                           with --switch (Linux) it is closed until opened on the machine itself
  nlink NAME [COMMAND...]                  log in there, from anywhere
  nlink NAME --keep [SESSION]              the same, in a shell that goes on when the connection is cut, and go
                                           back into it by itself (needs berthd on the machine)
  nlink list                               your machines
  nlink pcs                                after a login: the computers of your account
  nlink pcs forget NAME                    take one out, and cut its connections
  nlink pcs invite                         let one more in, from wherever it is
  nlink members                            after a login: your group, whose members log in to all its machines
  nlink members invite NAME [--group TITLE] [--as YOUR-NAME] [--yes]
                                           print what they have to run to be in it, with an account of their own
  nlink members promote NAME               let them add machines, invite and take out others; demote NAME undoes it
  nlink members forget NAME                take somebody out, and cut their connections
  nlink members leave                      go out yourself
  nlink update                             get the newest nlink, for this computer and then for all your machines
  nlink update NAME...                     put this computer's nlink on those machines, from anywhere. It cuts their
                                           connections. A machine that cannot be reached afterwards goes back.
                                           One with Windows gets the newest nlink by itself
  nlink usage                              after a login: what went through the relay this month, and the limit
  nlink account delete                     delete your account and what the relay keeps of it
  nlink forget NAME                        shut it out of the relay, and cut its connections
  nlink invite NAME [--name GUEST] [--for 1h] [--command COMMAND] [--welcome COMMAND]
                                           print a command that lets somebody in who is not on its network, once;
                                           they see what the welcome prints there when they join
  nlink guests NAME [forget GUEST]         who was invited there; take one out, and cut their connections
  nlink join CODE [--name NAME]            accept an invitation; "-" reads the code from stdin. Only one into a group needs an account
  nlink version | licenses

on a machine:
  nlink open [--for 8h]                    with a switch: let callers in, for a while
  nlink close                              with a switch: shut them out, also those who are in
  nlink status [--json]                    whether it is open, and who came in
on a machine, if you do not use add:
  nlink setup --machine <relay-url>        make this machine's key and print its id
  nlink serve [--to HOST:PORT]             let callers reach this machine's sshd
  nlink service install [--own-sshd --key PUB]  keep serving across reboots (Linux with systemd, Mac, Windows)
  nlink service status | uninstall
and where you are:
  nlink enroll NAME ID                     let that machine wait at the relay, and call it NAME
  nlink connect NAME                       for ssh:  ProxyCommand nlink connect NAME
after a login, enroll takes no ID: it asks for what this prints on the machine:
  nlink prove GROUP TIME`

// Names a machine cannot have, since  nlink NAME  would mean something else.
var commands = []string{"setup", "add", "list", "forget", "serve", "service", "enroll", "connect", "receive", "help",
	"open", "close", "status", "switch", "sshd", "prove", "login", "logout", "pcs", "usage", "account",
	"config", "invite", "guests", "join", "guest", "redeem", "version", "licenses", "members", "roster",
	"update", "replace", "renew", "settle", "supervise"}

func run(args []string) error {
	if len(args) > 0 { // these touch nothing
		switch args[0] {
		case "help", "-h", "-help", "--help":
			if len(args) > 1 && args[1] == "all" {
				fmt.Fprintln(stdout, usage)
			} else {
				fmt.Fprintln(stdout, shortUsage)
			}
			return nil
		case "version", "-v", "--version":
			fmt.Println(version())
			return nil
		case "licenses":
			licenses(os.Stdout)
			return nil
		}
	}
	if len(args) == 0 {
		if all, err := loadMachines(); err == nil && len(all) > 0 {
			return list(context.Background(), stdout)
		}
		return errors.New(shortUsage)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch args[0] {
	case "setup":
		return setup(args[1:])
	case "add":
		return add(ctx, args[1:])
	case "open", "close", "status":
		return switchCommand(args)
	case "switch": // for its unit
		dir, err := linkDir()
		if err != nil {
			return err
		}
		return runSwitch(ctx, dir)
	case "sshd": // for its unit
		return runSSHD(args[1:])
	case "supervise": // for the task of Windows
		return supervise(args[1:])
	case "receive":
		return receive(os.Stdin, os.Stdout)
	case "login":
		if len(args) > 2 {
			return errors.New(usage)
		}
		relay := ""
		if len(args) == 2 {
			relay = args[1]
		}
		return login(ctx, relay, openBrowser, stderr)
	case "logout":
		if len(args) != 1 {
			return errors.New(usage)
		}
		return logout(ctx, stderr)
	case "config":
		if len(args) != 1 {
			return errors.New(usage)
		}
		return configPage(ctx, openBrowser, stderr)
	case "invite":
		return invite(ctx, args[1:], os.Stdout, stderr)
	case "members":
		return membersCommand(ctx, args[1:], os.Stdin, stdout, stderr)
	case "roster": // on a machine, for members
		return rosterCommand(os.Stdin, os.Stdout)
	case "update":
		return updateCommand(ctx, args[1:], stdout)
	case "replace": // on a machine, for update
		return replace(os.Stdout)
	case "renew": // on a machine with Windows
		return renew(ctx, os.Stdout)
	case "settle":
		if len(args) == 1 { // as a subsystem
			sum, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			args = append(args, strings.TrimSpace(sum))
		}
		if len(args) != 2 {
			return errors.New(usage)
		}
		return settle(args[1], os.Stdout)
	case "guests":
		return guests(ctx, args[1:], stdout)
	case "join":
		return join(ctx, args[1:], stderr)
	case "guest", "redeem": // on a machine, for invite and for join
		return guestSide(args)
	case "prove":
		return prove(args[1:], os.Stdout)
	case "enroll":
		return enrollCommand(ctx, args[1:])
	case "forget":
		return forgetCommand(ctx, args[1:])
	case "list":
		return list(ctx, stdout)
	case "pcs":
		return pcsCommand(ctx, args[1:])
	case "usage":
		if len(args) != 1 {
			return errors.New(usage)
		}
		c, err := loggedIn()
		if err != nil {
			return err
		}
		return showUsage(ctx, c, time.Now(), stdout)
	case "account":
		if len(args) != 2 || args[1] != "delete" {
			return errors.New(usage)
		}
		c, err := loggedIn()
		if err != nil {
			return err
		}
		return deleteAccount(ctx, c, os.Stdin, openBrowser, stderr)
	case "serve":
		return serveCommand(ctx, args[1:])
	case "service":
		return service(args[1:])
	case "connect":
		return connectCommand(ctx, args[1:])
	}
	if strings.HasPrefix(args[0], "-") {
		return errors.New(usage)
	}
	return enter(ctx, args[0], args[1:])
}

func list(ctx context.Context, out io.Writer) error {
	if c, err := loadConfig(); err == nil && c.Group != "" {
		return listAccount(ctx, c, out)
	}
	all, err := loadMachines()
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		fmt.Fprintln(out, name)
	}
	return nil
}

// sshdState is how Windows' sshd tells the program it starts what its input and output are. Every program below inherits
// it, and an ssh.exe among them takes it for its own: it then loses its input, or never ends.
const sshdState = "c28fc6f98a2c44abbbd89d6a3037d0d9_POSIX_FD_STATE"

func main() {
	os.Unsetenv(sshdState)
	log.SetFlags(log.Ldate | log.Ltime)
	if answerSSH(os.Args[1:]) || answerFromPage(os.Args[1:]) {
		return
	}
	speakTheirLanguage()
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit == err { // ssh has said what it had to say
			os.Exit(exit.ExitCode())
		}
		name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		if errors.Is(err, errNeedsAPerson) {
			if os.Getenv(keptByLaunchd) != "" {
				os.Exit(0)
			}
			os.Exit(exitNeedsAPerson)
		}
		os.Exit(1)
	}
}
