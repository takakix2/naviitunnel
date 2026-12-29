package main

// Keeping nlink running on a Mac: launchd agents of the user. They run while the user is logged in at the Mac's screen.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type launchd struct{}

// labels are the names of the units there.
var labels = map[string]string{serveUnit: "online.navii.nlink.serve", sshdUnit: "online.navii.nlink.sshd", undoUnit: "online.navii.nlink.undo"}

// keptByLaunchd is set for what launchd starts. It has no list of exit codes to leave alone, only success: see main.
const keptByLaunchd = "NLINK_LAUNCHD"

func agentPath(home, unit string) string {
	return filepath.Join(home, "Library", "LaunchAgents", labels[unit]+".plist")
}

// When launchd starts something again.
const (
	always     = "<true/>"
	unlessDone = "<dict><key>SuccessfulExit</key><false/></dict>"
	once       = "<false/>"
)

// launchdAgent returns the property list of one service.
func launchdAgent(home, unit, again string, command ...string) string {
	text := func(s string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(s))
		return "<string>" + b.String() + "</string>"
	}
	args := ""
	for _, a := range command {
		args += "\n\t\t" + text(a)
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>` + text(labels[unit]) + `
	<key>ProgramArguments</key>
	<array>` + args + `
	</array>
	<key>EnvironmentVariables</key>
	<dict><key>HOME</key>` + text(home) + `<key>` + keptByLaunchd + `</key><string>1</string></dict>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key>` + again + `
	<key>ThrottleInterval</key><integer>5</integer>
	<key>ProcessType</key><string>Interactive</string>
	<key>StandardErrorPath</key>` + text(filepath.Join(dirIn(home), "service.log")) + `
</dict>
</plist>
`
}

func launchctl(args ...string) (string, error) {
	out, err := exec.Command("/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		err = fmt.Errorf("launchctl %s: %v %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return string(out), err
}

// screen is launchd's place for what runs while the user is logged in at the screen. The other one, for logins over
// ssh, will not do: at the next login at the screen everything would run twice.
func screen() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func (launchd) ready() error {
	if _, err := launchctl("print", screen()); err != nil {
		return errors.New("nobody is logged in at the screen of this Mac as this user; log in there first")
	}
	return nil
}

func (launchd) active(unit string) bool {
	out, err := launchctl("print", screen()+"/"+labels[unit])
	return err == nil && strings.Contains(out, "\tstate = running\n")
}

func (l launchd) remove(home string) error {
	for _, u := range []string{serveUnit, sshdUnit} {
		at := screen() + "/" + labels[u]
		if _, err := launchctl("print", at); err == nil {
			_, err := launchctl("bootout", at)
			for range 100 { // it returns before the service has ended, and until then there can be no new one
				if _, gone := launchctl("print", at); gone != nil {
					err = nil
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if err != nil {
				return err
			}
		}
		if err := os.Remove(agentPath(home, u)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (launchd) install(home, to, sshd string) error {
	bin := programPath(dirIn(home))
	type service struct{ unit, text string }
	var all []service
	if sshd != "" {
		all = append(all, service{sshdUnit, launchdAgent(home, sshdUnit, always, bin, "sshd", sshd)})
	}
	all = append(all, service{serveUnit, launchdAgent(home, serveUnit, unlessDone, bin, "serve", "--to", to)})
	if err := os.MkdirAll(filepath.Dir(agentPath(home, serveUnit)), 0o755); err != nil {
		return err
	}
	for _, s := range all {
		path := agentPath(home, s.unit)
		if err := os.WriteFile(path, []byte(s.text), 0o644); err != nil {
			return err
		}
		if _, err := launchctl("bootstrap", screen(), path); err != nil {
			return err
		}
	}
	return nil
}

func (l launchd) status() {
	for _, u := range []string{serveUnit, sshdUnit} {
		state := "not running"
		if l.active(u) {
			state = "running"
		}
		fmt.Printf("%s: %s\n", labels[u], state)
	}
}

func (launchd) whenLoggedOut(string) string {
	return "That Mac can be reached while it is awake and you are logged in at its screen."
}

func (launchd) restart(unit string) error {
	_, err := launchctl("kickstart", "-k", screen()+"/"+labels[unit])
	return err
}

// undoLater leaves an agent that only waits. Its list is not in LaunchAgents: it is not to come back at the next login.
func (l launchd) undoLater(before, now, unit string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	self := screen() + "/" + labels[undoUnit]
	text := launchdAgent(home, undoUnit, once, "/bin/sh", "-c",
		`sleep "$1"; mv -f "$2" "$3"; /bin/launchctl kickstart -k "$4"; exec /bin/launchctl bootout "$5"`,
		"sh", fmt.Sprint(int(undoAfter.Seconds())), before, now, screen()+"/"+labels[unit], self)
	path := filepath.Join(dirIn(home), "undo.plist")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return err
	}
	defer os.Remove(path) // launchd has read it
	_, err = launchctl("bootstrap", screen(), path)
	return err
}

func (launchd) keep() error {
	_, err := launchctl("bootout", screen()+"/"+labels[undoUnit])
	return err
}

var (
	pidLine   = regexp.MustCompile(`(?m)^\tpid = (\d+)$`)
	inodeLine = regexp.MustCompile(`(?m)^i(\d+)$`)
)

// program can only read the file that is there now, so it asks lsof whether the process was started from that one.
func (launchd) program(unit string) (string, error) {
	out, err := launchctl("print", screen()+"/"+labels[unit])
	if err != nil {
		return "", err
	}
	pid := pidLine.FindStringSubmatch(out)
	if pid == nil {
		return "", errors.New("it does not run")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	f, err := os.Open(programPath(dirIn(home)))
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	open, err := exec.Command("/usr/sbin/lsof", "-nP", "-a", "-p", pid[1], "-d", "txt", "-F", "i").Output()
	if err != nil {
		return "", fmt.Errorf("lsof: %w", err)
	}
	for _, m := range inodeLine.FindAllStringSubmatch(string(open), -1) {
		if m[1] == inode(info) {
			return sumOf(f)
		}
	}
	return "", nil // another one
}
