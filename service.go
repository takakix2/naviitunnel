package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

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
	return os.Rename(tmp.Name(), dest)
}

// programPath is where add puts this program on a machine.
func programPath(dir string) string { return filepath.Join(dir, "bin", "nlink") }

func unitDir(home string) string { return filepath.Join(home, ".config", "systemd", "user") }

// removeUnits stops and removes what an earlier install left. The switch comes first: it would start the others again.
func removeUnits(home string) error {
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
	return nil
}

// startService installs the units, for now and for every boot. sshd is empty when "to" is an sshd that is not ours.
// Whether there is a switch is for switch.json to say; then nothing is open until it is opened.
func startService(home, to, sshd string) error {
	folder := unitDir(home)
	dir := dirIn(home)
	bin := programPath(dir)
	if err := copySelf(bin); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	withSwitch := hasSwitch(dir)
	// What an earlier install of the other kind left would open the machine at boot, or close it.
	if err := removeUnits(home); err != nil {
		return err
	}
	all := units(bin, to, sshd, withSwitch)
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

// keepWhenLoggedOut lets the units run with nobody logged in. It returns what to do by hand if that is not allowed.
func keepWhenLoggedOut(name string) string {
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

func service(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if runtime.GOOS != "linux" {
		return errors.New("service is for Linux (systemd) so far; on this system run  nlink serve  yourself")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	switch args[0] {
	case "status":
		cmd := systemctlCommand("--no-pager", "status", switchUnit, serveUnit, sshdUnit)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		cmd.Run()
		return nil
	case "uninstall":
		if err := removeUnits(home); err != nil {
			return err
		}
		if err := systemctl("daemon-reload"); err != nil {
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
	if note := keepWhenLoggedOut(strconv.Itoa(os.Getuid())); note != "" {
		fmt.Fprintf(stdout, "note: %v\n", note)
	}
	return nil
}
