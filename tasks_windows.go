package main

// Keeping nlink running on Windows: a scheduled task of the user, which needs no administrator. It starts when the user
// signs in, and runs  nlink supervise , which starts serve and our own sshd again whenever they end.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

type tasks struct{}

// taskName differs between the users of a computer, who share one list of tasks.
func taskName(home string) string { return "NaviiTunnel (" + filepath.Base(home) + ")" }

func system32(name string) string { return filepath.Join(os.Getenv("SystemRoot"), "System32", name) }

func schtasks(args ...string) error {
	out, err := exec.Command(system32("schtasks.exe"), args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks %s: %v %s", args[0], err, bytes.TrimSpace(out))
	}
	return nil
}

// taskXML describes the task. conhost gives the programs a console without a window. 5 is the lowest priority that is
// still the normal one; what is run over ssh would inherit less.
func taskXML(userID, command string, args ...string) string {
	text := func(s string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	line := "--headless " + windows.ComposeCommandLine(append([]string{command}, args...))
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>NaviiTunnel: log in to this computer from anywhere (nlink)</Description></RegistrationInfo>
  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>` + text(userID) + `</UserId></LogonTrigger></Triggers>
  <Principals><Principal id="Author">
    <UserId>` + text(userID) + `</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel>
  </Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <IdleSettings><StopOnIdleEnd>false</StopOnIdleEnd><RestartOnIdle>false</RestartOnIdle></IdleSettings>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
    <RestartOnFailure><Interval>PT1M</Interval><Count>999</Count></RestartOnFailure>
  </Settings>
  <Actions Context="Author"><Exec>
    <Command>` + text(system32("conhost.exe")) + `</Command><Arguments>` + text(line) + `</Arguments>
  </Exec></Actions>
</Task>
`
}

// forWindows is text as Windows' own programs write it: UTF-16 with a mark in front.
func forWindows(s string) []byte {
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(strings.ReplaceAll(s, "\n", "\r\n"))) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

func (tasks) ready() error { return nil }

func (t tasks) install(home, to, sshd string) error {
	u, err := user.Current()
	if err != nil {
		return err
	}
	args := []string{"supervise", "--home", home, "--to", to}
	if sshd != "" {
		args = append(args, "--sshd", sshd)
	}
	path := filepath.Join(dirIn(home), "task.xml")
	if err := os.WriteFile(path, forWindows(taskXML(u.Username, programPath(dirIn(home)), args...)), 0o600); err != nil {
		return err
	}
	defer os.Remove(path) // Windows has read it
	if err := schtasks("/create", "/f", "/tn", taskName(home), "/xml", path); err != nil {
		return err
	}
	if err := schtasks("/run", "/tn", taskName(home)); err != nil {
		return err
	}
	for range 150 {
		if t.active(serveUnit) && (sshd == "" || t.active(sshdUnit)) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("it did not start; it needs this user to be signed in to Windows, at the screen")
}

func (t tasks) remove(home string) error {
	name := taskName(home)
	if schtasks("/query", "/tn", name) == nil {
		schtasks("/end", "/tn", name) // which fails if it does not run
		if err := schtasks("/delete", "/f", "/tn", name); err != nil {
			return err
		}
	}
	all, err := loadRunning(dirIn(home))
	if err != nil {
		return err
	}
	return all[supervisor].kill() // and with it all that it started
}

func (tasks) active(unit string) bool {
	dir, err := linkDir()
	if err != nil {
		return false
	}
	all, err := loadRunning(dir)
	return err == nil && all[unit].runs()
}

func (t tasks) status() {
	for _, u := range []string{serveUnit, sshdUnit} {
		state := "not running"
		if t.active(u) {
			state = "running"
		}
		fmt.Printf("%s: %s\n", strings.TrimSuffix(u, ".service"), state)
	}
}

func (tasks) whenLoggedOut(string) string {
	return "That PC can be reached while it is awake and you are signed in to Windows."
}

func (tasks) restart(unit string) error {
	dir, err := linkDir()
	if err != nil {
		return err
	}
	all, err := loadRunning(dir)
	if err != nil {
		return err
	}
	return all[unit].kill() // the supervisor starts it again
}

// undoing is what the supervisor does once it is time, unless the file with it is gone by then.
type undoing struct {
	Before string    `json:"before"`
	Now    string    `json:"now"`
	Unit   string    `json:"unit"`
	Set    time.Time `json:"set"`
}

func undoPath(dir string) string { return filepath.Join(dir, "undo.json") }

func loadUndoing(dir string) (u undoing, waits bool) {
	b, err := os.ReadFile(undoPath(dir))
	return u, err == nil && json.Unmarshal(b, &u) == nil
}

func (tasks) undoLater(before, now, unit string) error {
	dir, err := linkDir()
	if err != nil {
		return err
	}
	if _, waits := loadUndoing(dir); waits {
		return errors.New("the last update is not settled yet; try again in a minute")
	}
	if err := outOfTheWay(before); err != nil {
		return err
	}
	b, _ := json.Marshal(undoing{before, now, unit, time.Now()})
	return writePrivate(undoPath(dir), b)
}

// outOfTheWay removes a program. One that still runs is only given a name that moveOver looks for.
func outOfTheWay(path string) error {
	err := os.Remove(path)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return os.Rename(path, filepath.Join(filepath.Dir(path), fmt.Sprintf(".new-%d.old", time.Now().UnixNano())))
}

func (tasks) keep() error {
	dir, err := linkDir()
	if err != nil {
		return err
	}
	return os.Remove(undoPath(dir))
}

// program can only read the file that is there now. The service runs that one if it was started after the update.
func (tasks) program(unit string) (string, error) {
	dir, err := linkDir()
	if err != nil {
		return "", err
	}
	all, err := loadRunning(dir)
	if err != nil {
		return "", err
	}
	u, waits := loadUndoing(dir)
	if p := all[unit]; !p.runs() || waits && p.Started < u.Set.UnixNano() {
		return "", errors.New("it was not started again yet")
	}
	f, err := os.Open(programPath(dir))
	if err != nil {
		return "", err
	}
	defer f.Close()
	return sumOf(f)
}

// undoInTime is the supervisor's part.
func (t tasks) undoInTime(dir string) {
	for ; ; time.Sleep(time.Second) {
		u, waits := loadUndoing(dir)
		if !waits || time.Since(u.Set) < undoAfter {
			continue
		}
		log.Print("nobody came in through the new nlink; going back to the one before")
		if _, err := os.Stat(u.Before); err == nil {
			err = outOfTheWay(u.Now)
			if err == nil {
				err = os.Rename(u.Before, u.Now)
			}
			if err != nil {
				log.Print(err)
				continue
			}
		}
		if err := os.Remove(undoPath(dir)); err != nil {
			log.Print(err)
		}
		if err := t.restart(u.Unit); err != nil {
			log.Print(err)
		}
	}
}

// supervisor is the name of the supervisor itself among what runs.
const supervisor = "supervisor"

// process is one that was started. Windows gives numbers out again, but not with the same time.
type process struct {
	PID     uint32 `json:"pid"`
	Started int64  `json:"started"`
}

func runningPath(dir string) string { return filepath.Join(dir, "running.json") }

func loadRunning(dir string) (map[string]process, error) {
	all := map[string]process{}
	b, err := os.ReadFile(runningPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	return all, err
}

func startedAt(h windows.Handle) (int64, error) {
	var created, exited, kernel, inUser windows.Filetime
	err := windows.GetProcessTimes(h, &created, &exited, &kernel, &inUser)
	return created.Nanoseconds(), err
}

func processOf(pid int) (process, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return process{}, err
	}
	defer windows.CloseHandle(h)
	at, err := startedAt(h)
	return process{uint32(pid), at}, err
}

// open returns 0 if the process has ended.
func (p process) open(access uint32) windows.Handle {
	if p.PID == 0 {
		return 0
	}
	h, err := windows.OpenProcess(access|windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, p.PID)
	if err != nil {
		return 0
	}
	at, err := startedAt(h)
	if over, werr := windows.WaitForSingleObject(h, 0); err != nil || at != p.Started || werr != nil || over == windows.WAIT_OBJECT_0 {
		windows.CloseHandle(h)
		return 0
	}
	return h
}

func (p process) runs() bool {
	h := p.open(0)
	if h == 0 {
		return false
	}
	windows.CloseHandle(h)
	return true
}

func (p process) kill() error {
	h := p.open(windows.PROCESS_TERMINATE)
	if h == 0 {
		return nil
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil {
		return err
	}
	_, err := windows.WaitForSingleObject(h, 10_000)
	return err
}

// endTogether makes all that this process starts end with it, however it ends. What asks to be left out may be, as
// under Windows' own sshd: that is how something started over ssh can outlive the login.
func endTogether() error {
	job, err := windows.CreateJobObject(nil, nil) // never closed: Windows does it when this process ends
	if err != nil {
		return err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	return windows.AssignProcessToJobObject(job, windows.CurrentProcess())
}

// supervise is what the task runs.
func supervise(args []string) error {
	fs := newFlags("supervise")
	home := fs.String("home", "", "whose .nlink it is")
	to := fs.String("to", "", "as for serve")
	sshd := fs.String("sshd", "", "the sshd to run beside it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *home == "" || *to == "" || fs.NArg() > 0 {
		return errors.New(usage)
	}
	if err := os.Setenv("USERPROFILE", *home); err != nil {
		return err
	}
	dir := dirIn(*home)
	out, err := openLog(filepath.Join(dir, "service.log"))
	if err != nil {
		return err
	}
	defer out.Close()
	log.SetOutput(out)
	if err := endTogether(); err != nil {
		return err
	}

	var mu sync.Mutex
	all := map[string]process{}
	note := func(name string, pid int) {
		p, err := processOf(pid)
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			all[name] = p
			b, _ := json.Marshal(all)
			err = writePrivate(runningPath(dir), b)
		}
		if err != nil {
			log.Printf("%s: %v", name, err)
		}
	}
	note(supervisor, os.Getpid())

	var units sync.WaitGroup
	run := func(unit string, args ...string) {
		for {
			cmd := exec.Command(programPath(dir), args...)
			cmd.Stdout, cmd.Stderr = io.Discard, out
			err := cmd.Start()
			if err == nil {
				note(unit, cmd.Process.Pid)
				err = cmd.Wait()
			}
			var exit *exec.ExitError
			if _, waits := loadUndoing(dir); !waits && errors.As(err, &exit) && exit.ExitCode() == exitNeedsAPerson {
				log.Printf("%s waits for a person", unit)
				return
			}
			log.Printf("%s ended (%v); starting it again", unit, err)
			time.Sleep(5 * time.Second)
		}
	}
	go tasks{}.undoInTime(dir)
	if *sshd != "" {
		units.Go(func() { run(sshdUnit, "sshd", *sshd) })
	}
	units.Go(func() { run(serveUnit, "serve", "--to", *to) })
	units.Wait()
	return nil
}

// openLog begins a new log once in a while, and keeps the one before.
func openLog(path string) (*os.File, error) {
	if st, err := os.Stat(path); err == nil && st.Size() > 4<<20 {
		os.Rename(path, path+".old")
	}
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
}
