package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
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
