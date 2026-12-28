package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestKeepGoesBackInOnlyAfterACut(t *testing.T) {
	type turn struct {
		code int
		said string
		last time.Duration
	}
	for name, c := range map[string]struct {
		turns []turn
		waits []time.Duration
		says  string
		fails bool
	}{
		"left":                {turns: []turn{{0, "Connection closed.", time.Hour}}, says: "Connection closed."},
		"berth failed":        {turns: []turn{{1, "berth: no", 0}}, says: "berth: no", fails: true},
		"ssh was interrupted": {turns: []turn{{255, "", time.Hour}, {512, "", 0}}, waits: []time.Duration{1e9}, says: "stopped"},
		"cut twice": {
			turns: []turn{{255, "", time.Hour}, {255, "", time.Hour}, {0, "", time.Hour}},
			waits: []time.Duration{time.Second, time.Second}, says: "going back in",
		},
		"away for a while": {
			turns: []turn{{255, "", time.Hour}, {255, "x\r\nno network\r\n", 0}, {255, "nlink: no network\r\nConnection closed by UNKNOWN port 65535\r\n", 0}, {255, "", 0}, {255, "", 0}, {255, "", 0}, {255, "", 0}, {0, "", 0}},
			waits: []time.Duration{1e9, 2e9, 4e9, 8e9, 16e9, 30e9, 30e9}, says: "not yet: no network",
		},
		"ended meanwhile": {turns: []turn{{255, "", time.Hour}, {exitGone, "", 0}}, waits: []time.Duration{1e9}, says: "not there any more"},
		"shut out":        {turns: []turn{{255, "", time.Hour}, {255, "Permission denied (publickey).", 0}}, waits: []time.Duration{1e9}, says: "Permission denied", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var waits []time.Duration
				var ended time.Time
				n := 0
				var say strings.Builder
				err := keepGoing(t.Context(), "box", "me", func(again bool) (int, string, error) {
					if again != (n > 0) {
						t.Error("again")
					}
					if n > 0 {
						waits = append(waits, time.Since(ended))
					}
					x := c.turns[n]
					n++
					time.Sleep(x.last)
					ended = time.Now()
					return x.code, x.said, nil
				}, &say)
				if (err != nil) != c.fails || n != len(c.turns) || !slices.Equal(waits, c.waits) {
					t.Errorf("%v, %d turns, %v", err, n, waits)
				}
				if strings.Count(say.String(), c.says) != max(1, strings.Count(name, "twice")*2) {
					t.Errorf("%q", say.String())
				}
			})
		})
	}
}

func TestKeepStopsWhenAskedTo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		var say strings.Builder
		if err := keepGoing(ctx, "box", "me", func(bool) (int, string, error) { return 255, "", nil }, &say); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(say.String(), "nlink box --keep me") {
			t.Errorf("%q", say.String())
		}
	})
}

// The scripts run in the real sh, with a berth that writes down how it was called.
func TestKeepScripts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("they are for the machine's sh")
	}
	home := t.TempDir()
	run := func(script string) (string, int) {
		cmd := exec.Command("sh", "-c", script)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		out, _ := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), cmd.ProcessState.ExitCode()
	}
	if out, code := run(hasBerth); code != exitNoBerth {
		t.Fatalf("%q %d", out, code)
	}
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := "#!/bin/sh\nif [ $1 = ls ]; then echo '* a.b   /bin/sh'; echo '  build  /bin/sh'; else echo \"$@\" in \"$XDG_RUNTIME_DIR\"; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "berth"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, code := run(hasBerth); code != 0 {
		t.Fatalf("%q %d", out, code)
	}
	for _, c := range []struct {
		session string
		again   bool
		code    int
	}{{"new", false, 0}, {"new", true, exitGone}, {"build", true, 0}, {"buil", true, exitGone}, {"a.b", true, 0}, {"axb", true, exitGone}} {
		out, code := run(attachTo(c.session, c.again))
		if code != c.code || code == 0 && !strings.HasPrefix(out, "attach "+c.session+" in") {
			t.Errorf("%+v: %q %d", c, out, code)
		}
	}
}
