package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPowerShellScriptIsASCII(t *testing.T) {
	for i, c := range []byte(joinPowerShell) {
		if c > 126 {
			t.Fatalf("byte %d is %#x", i, c)
		}
	}
}

// The scripts in the shells of Windows, with a small program in place of nlink. The rest is in relay/test.
func TestJoinOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only on Windows")
	}
	src, program := filepath.Join(t.TempDir(), "main.go"), filepath.Join(t.TempDir(), "fake.exe")
	const code = `package main
import ("fmt"; "os"; "time")
func main() {
	switch os.Args[1] {
	case "--version": fmt.Println("fake 1")
	case "stay": time.Sleep(time.Minute)
	case "join":
		fmt.Printf("%q %s\n", os.Args[2:], os.Getenv("NLINK_INVITE"))
		if len(os.Args) > 2 && os.Args[2] == "bad" { os.Exit(3) }
	}
}`
	if err := os.WriteFile(src, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", program, src).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	exe, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	var gz bytes.Buffer
	g := gzip.NewWriter(&gz)
	g.Write(exe)
	g.Close()
	var sums []string
	for _, arch := range []string{"amd64", "arm64"} {
		sums = append(sums, fmt.Sprintf("%x  nlink-windows-%s", sha256.Sum256(exe), arch), fmt.Sprintf("%x  nlink-linux-%s", sha256.Sum256(exe), arch),
			fmt.Sprintf("%x  nlink-mac-%s", sha256.Sum256(exe), arch))
	}
	var relay *httptest.Server
	relay = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		give := func(script string) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprint(w, strings.ReplaceAll(withSums(script, sums), "@RELAY@", relay.URL))
		}
		switch r.URL.Path {
		case "/join":
			give(joinScript)
		case "/join.ps1":
			give(strings.ReplaceAll(joinPowerShell, "'Environment'", `"$env:NLINK_TEST_KEY"`)) // never the real PATH
		case "/other.ps1":
			give(strings.ReplaceAll(joinPowerShell, "@SUMS@", strings.Repeat("0", 64)+"  nlink-windows-amd64\n"+strings.Repeat("0", 64)+"  nlink-windows-arm64"))
		default:
			w.Write(gz.Bytes())
		}
	}))
	t.Cleanup(relay.Close) // after the parallel ones

	for _, shell := range []string{"powershell", "pwsh"} {
		if _, err := exec.LookPath(shell); err != nil {
			t.Logf("no %s here", shell)
			continue
		}
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			home := filepath.Join(t.TempDir(), "with a space")
			bin := filepath.Join(home, ".nlink", "bin")
			key := `Software\nlink-test-` + shell
			reg := func(args ...string) string {
				b, _ := exec.Command("reg", args...).CombinedOutput()
				return string(b)
			}
			reg("add", `HKCU\`+key, "/v", "Path", "/t", "REG_EXPAND_SZ", "/d", `%USERPROFILE%\mine;`, "/f")
			t.Cleanup(func() { reg("delete", `HKCU\`+key, "/f") })
			run := func(command string) (string, error) {
				if shell == "powershell" {
					// As every window of a new PC has it; it hides some of what .NET has.
					command = "Import-Module PSReadLine -RequiredVersion 2.0.0; " + command
				}
				cmd := exec.Command(shell, "-NoProfile", "-Command", command)
				cmd.Env = append(os.Environ(), "USERPROFILE="+home, "NLINK_TEST_KEY="+key)
				b, err := cmd.CombinedOutput()
				return string(b), err
			}
			line := func(path, args string) string { return `iex "& { $(irm ` + relay.URL + path + `) } ` + args + `"` }
			expect := func(command string, ok bool, want ...string) {
				t.Helper()
				out, err := run(command)
				if (err == nil) != ok {
					t.Errorf("%s: %v\n%s", command, err, out)
				}
				for _, w := range want {
					if !strings.Contains(out, w) {
						t.Errorf("%s: no %q in\n%s", command, w, out)
					}
				}
			}
			alone := func() {
				t.Helper()
				if e, _ := os.ReadDir(bin); len(e) != 1 || e[0].Name() != "nlink.exe" {
					t.Errorf("%v", e)
				}
			}
			expect(line("/other.ps1", "x"), false, "not the program this script was made for")
			if e, _ := os.ReadDir(bin); len(e) != 0 {
				t.Errorf("%v", e)
			}
			// Its failures are the caller's to see, and its settings are not left behind.
			expect(line("/join.ps1", "ABCDE-12345 --name box")+`; "$ErrorActionPreference $ProgressPreference"`, true,
				"fake 1", `["ABCDE-12345" "--name" "box" "--relay" "`+relay.URL+`"]`, "Continue Continue")
			alone()
			if out := reg("query", `HKCU\`+key, "/v", "Path"); strings.Contains(out, ".nlink") {
				t.Errorf("a guest's PATH was changed: %s", out)
			}
			for range 2 {
				expect(line("/join.ps1", "")+"; nlink --version", true, "fake 1", "nlink config")
			}
			if out := reg("query", `HKCU\`+key, "/v", "Path"); !strings.Contains(out, `REG_EXPAND_SZ    %USERPROFILE%\mine;`+bin+"\r\n") {
				t.Errorf("%s", out)
			}
			if e, _ := os.ReadDir(bin); len(e) != 5 {
				t.Errorf("%v", e)
			}
			for _, arch := range []string{"amd64", "arm64"} {
				os.Remove(filepath.Join(bin, "nlink-linux-"+arch))
				os.Remove(filepath.Join(bin, "nlink-mac-"+arch))
			}
			// Not  irm ... | iex : Defender takes that command line for a trojan (Commando.B!ml), so we hand it to nobody.
			expect(line("/join.ps1", "bad"), false, "join failed")
			expect("irm "+relay.URL+`/join.ps1 -OutFile $env:USERPROFILE\j.ps1; $env:NLINK_INVITE = 'secret'; `+shell+` -NoProfile -ExecutionPolicy Bypass -File $env:USERPROFILE\j.ps1`,
				true, "fake 1", `["--relay" "`+relay.URL+`"] secret`)
			expect("~/.nlink/bin/nlink.exe --version", true, "fake 1")

			// Another version is there, and running.
			old := filepath.Join(bin, "nlink.exe")
			if err := os.WriteFile(old, append(bytes.Clone(exe), 0), 0o700); err != nil {
				t.Fatal(err)
			}
			stay := exec.Command(old, "stay")
			if err := stay.Start(); err != nil {
				t.Fatal(err)
			}
			expect(line("/join.ps1", "again"), true, `["again" "--relay" "`)
			if b, _ := os.ReadFile(old); !bytes.Equal(b, exe) {
				t.Error("it was not replaced")
			}
			stay.Process.Kill()
			stay.Wait()
			if err := os.WriteFile(old, []byte("damaged"), 0o700); err != nil {
				t.Fatal(err)
			}
			expect(line("/join.ps1", "once more"), true, `["once" "more" "--relay"`)
			alone()
		})
	}
	t.Run("Git Bash", func(t *testing.T) {
		t.Parallel()
		git, err := exec.LookPath("git")
		sh := filepath.Join(filepath.Dir(git), "..", "..", "usr", "bin", "sh.exe")
		if p := filepath.Join(filepath.Dir(git), "..", "usr", "bin", "sh.exe"); err == nil {
			if _, err := os.Stat(p); err == nil {
				sh = p
			}
		}
		if _, err := os.Stat(sh); err != nil {
			t.Skip("no Git Bash here")
		}
		home := t.TempDir()
		cmd := exec.Command(sh, "-lc", "curl -fsSL "+relay.URL+"/join | sh -s -- ABCDE-12345 --name box; command ls -A ~/.nlink/bin")
		cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), `["ABCDE-12345" "--name" "box" "--relay" "`+relay.URL+`"]`) || !strings.HasSuffix(string(out), "\nnlink.exe\n") {
			t.Errorf("%v\n%s", err, out)
		}
	})
}
