package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// keeper starts nlink serve and our own sshd again whenever they end, and at boot or login.
type keeper interface {
	ready() error                        // whether it can be used now
	install(home, to, sshd string) error // as startService says; an earlier install has been removed
	remove(home string) error            // stops them as well
	active(unit string) bool             // serveUnit or sshdUnit
	status()                             // prints it for people
	whenLoggedOut(user string) string    // lets them run then, or returns what a person should know

	// For update. The services themselves go on while these run, but for the one that is restarted.
	restart(unit string) error                   // need not wait for it
	undoLater(before, now, unit string) error    // moves before to now and restarts, after undoAfter; one at a time
	keep() error                                 // calls that off
	program(unit string) (sum string, err error) // SHA-256 of what the unit runs, which need not be the file there now
}

var services = func() keeper {
	switch runtime.GOOS {
	case "darwin":
		return launchd{}
	case "windows":
		return tasks{}
	}
	return systemd{}
}()

// canBeReached tells whether this system can be a machine, and not only the computer one sits at.
func canBeReached() bool {
	return slices.Contains([]string{"linux", "darwin", "windows"}, runtime.GOOS)
}

const (
	serveUnit = "nlink.service"
	sshdUnit  = "nlink-sshd.service"
)

// units returns the systemd user units for serving, by file name. With sshd set, a key-only sshd runs beside it. With a
// switch, both are run only by the switch's own unit, and only while that one runs.
func units(bin, to, sshd string, withSwitch bool) map[string]string {
	unit := func(description, needs, command, more string, atBoot bool) string {
		s := "[Unit]\nDescription=" + description + "\n" + needs + "StartLimitIntervalSec=0\n\n" +
			"[Service]\nExecStart=" + command + "\nRestart=always\nRestartSec=5\n" + more
		if atBoot {
			s += "\n[Install]\nWantedBy=default.target\n"
		}
		return s
	}
	needs := ""
	if withSwitch {
		needs = "BindsTo=" + switchUnit + "\nAfter=" + switchUnit + "\n"
	}
	out := map[string]string{}
	if withSwitch {
		out[switchUnit] = unit("nlink: the maintenance switch", "", fmt.Sprintf("%q switch", bin), "", true)
	}
	if sshd != "" {
		out[sshdUnit] = unit("Key-only sshd for nlink (127.0.0.1 only)", needs, fmt.Sprintf("%q sshd %q", bin, sshd), "", !withSwitch)
		needs += "After=" + sshdUnit + "\nWants=" + sshdUnit + "\n"
	}
	out[serveUnit] = unit("nlink: reach this machine over ssh through a relay", needs, fmt.Sprintf("%q serve --to %s", bin, to),
		fmt.Sprintf("RestartPreventExitStatus=%d\n", exitNeedsAPerson), !withSwitch)
	return out
}

func systemctlCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
	if os.Getenv("XDG_RUNTIME_DIR") == "" { // a login without PAM, such as through our own sshd, has none
		cmd.Env = append(os.Environ(), fmt.Sprintf("XDG_RUNTIME_DIR=/run/user/%d", os.Getuid()))
	}
	return cmd
}

func systemctl(args ...string) error {
	out, err := systemctlCommand(args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// copySelf puts the running program at dest, so the unit does not point into a build folder or an AppImage mount.
func copySelf(dest string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if same, _ := filepath.EvalSymlinks(self); same == dest {
		return nil
	}
	src, err := os.Open(self)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".nlink-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = io.Copy(tmp, src); err == nil {
		err = tmp.Chmod(0o755)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), dest); err == nil || runtime.GOOS != "windows" {
		return err
	}
	// One that is running cannot be replaced there, but it can be moved out of the way.
	if err := os.Rename(dest, tmp.Name()+".old"); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dest)
}

// programPath is where add puts this program on a machine.
func programPath(dir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "bin", "nlink.exe")
	}
	return filepath.Join(dir, "bin", "nlink")
}

func unitDir(home string) string { return filepath.Join(home, ".config", "systemd", "user") }

// systemd keeps them on Linux, as units of the user.
type systemd struct{}

func (systemd) ready() error { return nil }

func (systemd) active(unit string) bool { return systemctl("is-active", "--quiet", unit) == nil }

// remove takes the switch first: it would start the others again.
func (systemd) remove(home string) error {
	for _, u := range []string{switchUnit, serveUnit, sshdUnit} {
		path := filepath.Join(unitDir(home), u)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if err := systemctl("disable", "--now", u); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return systemctl("daemon-reload")
}

func (systemd) install(home, to, sshd string) error {
	folder := unitDir(home)
	dir := dirIn(home)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	withSwitch := hasSwitch(dir)
	all := units(programPath(dir), to, sshd, withSwitch)
	for u, text := range all {
		if err := os.WriteFile(filepath.Join(folder, u), []byte(text), 0o644); err != nil {
			return err
		}
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	start := []string{sshdUnit, serveUnit}
	if withSwitch {
		start = []string{switchUnit}
	}
	for _, u := range start {
		if _, ok := all[u]; !ok {
			continue
		}
		if err := systemctl("enable", "--now", u); err != nil {
			return err
		}
	}
	return nil
}

func (systemd) whenLoggedOut(name string) string {
	lingers := func() bool {
		out, err := exec.Command("loginctl", "show-user", name, "-p", "Linger", "--value").Output()
		return err == nil && strings.TrimSpace(string(out)) == "yes"
	}
	if lingers() {
		return ""
	}
	exec.Command("loginctl", "--no-ask-password", "enable-linger", name).Run()
	if lingers() {
		return ""
	}
	return "To keep it running after a reboot, run this once on that machine:\n\n  sudo loginctl enable-linger " + name
}

func (systemd) status() {
	cmd := systemctlCommand("--no-pager", "status", switchUnit, serveUnit, sshdUnit)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Run()
}

func (systemd) restart(unit string) error { return systemctl("--no-block", "restart", unit) }

func (systemd) undoLater(before, now, unit string) error {
	undo := exec.Command("systemd-run", "--user", "--quiet", "--collect", "--unit="+undoUnit, fmt.Sprintf("--on-active=%ds", int(undoAfter.Seconds())),
		"--timer-property=AccuracySec=1s", "/bin/sh", "-c", `mv -f "$1" "$2"; systemctl --user restart "$3"`, "sh", before, now, unit)
	undo.Env = systemctlCommand().Env
	if b, err := undo.CombinedOutput(); err != nil {
		return errors.New(strings.TrimSpace(string(b)))
	}
	return nil
}

func (systemd) keep() error { return systemctl("stop", undoUnit+".timer") }

func (systemd) program(unit string) (string, error) {
	pid, err := systemctlCommand("show", "-p", "MainPID", "--value", unit).Output()
	if err != nil {
		return "", err
	}
	f, err := os.Open("/proc/" + strings.TrimSpace(string(pid)) + "/exe")
	if err != nil {
		return "", err
	}
	defer f.Close()
	return sumOf(f)
}

// startService installs the services, for now and for every boot. sshd is empty when "to" is an sshd that is not ours.
// Whether there is a switch is for switch.json to say; then nothing is open until it is opened.
func startService(home, to, sshd string) error {
	if err := copySelf(programPath(dirIn(home))); err != nil {
		return err
	}
	// What an earlier install of the other kind left would open the machine at boot, or close it.
	if err := services.remove(home); err != nil {
		return err
	}
	return services.install(home, to, sshd)
}

func service(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if !canBeReached() {
		return errors.New("service is for Linux, macOS and Windows; on this system run  nlink serve  yourself")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	switch args[0] {
	case "status":
		services.status()
		return nil
	case "uninstall":
		if err := services.remove(home); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "removed. This machine is no longer reachable through the relay.\nKeys and settings are still in %s\n", dirIn(home))
		return nil
	case "install":
		return installService(home, args[1:])
	}
	return errors.New(usage)
}

func installService(home string, args []string) error {
	dir := dirIn(home)
	fs := newFlags("service install")
	to := fs.String("to", "127.0.0.1:22", "the sshd to hand callers to")
	own := fs.Bool("own-sshd", false, "also run a key-only sshd on 127.0.0.1 and serve that")
	port := fs.Int("port", 0, "with --own-sshd: the port it listens on (a free one from 2222, if not given)")
	keyFile := fs.String("key", "", "with --own-sshd: a file with the public keys that may log in")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if _, err := loadConfig(); err != nil {
		return err
	}
	if _, err := loadKey(); err != nil {
		return err
	}
	var err error
	if *own {
		err = installOwnSSHD(home, dir, *port, *keyFile)
	} else if err = refusePasswordSSHD(*to); err == nil {
		// Asked now, at the terminal, rather than found later in a unit's log.
		err = startService(home, *to, "")
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "serving. It starts again by itself; see  nlink service status\n")
	if note := services.whenLoggedOut(strconv.Itoa(os.Getuid())); note != "" {
		fmt.Fprintf(stdout, "note: %v\n", note)
	}
	return nil
}
