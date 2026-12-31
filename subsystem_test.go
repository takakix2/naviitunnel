package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Every command that is a subsystem on Windows has to be one that main knows.
func TestSubsystemsAreCommands(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(ownSubsystems("D:/x/nlink.exe")), "\n")
	if len(lines) != 4 {
		t.Fatalf("%d subsystems", len(lines))
	}
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 4 || f[0] != "Subsystem" || !strings.HasPrefix(f[1], "nlink-") || f[2] != `"D:/x/nlink.exe"` {
			t.Errorf("odd line: %s", l)
		} else if !strings.Contains(string(b), `"`+f[3]+`"`) {
			t.Errorf("%s is no command", f[3])
		}
	}
	if own := strings.Contains(sshdConfig(t.TempDir(), 22), "Subsystem nlink-"); own != (runtime.GOOS == "windows") {
		t.Errorf("in sshd_config: %v", own)
	}
}

func TestAProgramThatDoesNotEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	started := time.Now()
	if err := runWithin(200*time.Millisecond, exec.Command("sleep", "30")); !errors.Is(err, errNoAnswer) {
		t.Errorf("no answer: %v", err)
	}
	if d := time.Since(started); d > 5*time.Second {
		t.Errorf("gave up after %s", d)
	}
	if err := runWithin(20*time.Second, exec.Command("true")); err != nil {
		t.Errorf("one that ends: %v", err)
	}
	var exit *exec.ExitError
	if err := runWithin(20*time.Second, exec.Command("sh", "-c", "exit 3")); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("one that fails: %v", err)
	}
}
