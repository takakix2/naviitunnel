// Release builds the archives to hand to people, one for each system, into dist/release:
//
//	go run ./release
//	go run ./release updates  instead, signed, what nlink updates itself from, into dist/updates; see updates.go
//	go run ./release relay    instead, what the relay hands out at /join, into relay/public
//	go run ./release mac      instead, only what mac.sh signs; see mac.go
//	go run ./release notices  instead, THIRD-PARTY-NOTICES.txt, after a change of what nlink is built with
//	go run ./release quic     instead, only what build.sh needs; see quic.go
//
// Each has nlink, the Linux and Mac programs that "nlink add" puts on machines, a README and the version. Any computer
// with Go makes them all, but the Mac programs come from mac.sh, signed. --unsigned builds them here instead, for tests
// and for a relay of your own.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed README.txt
var readme string

//go:embed join.sh
var joinScript string

//go:embed join.ps1
var joinPowerShell string

const (
	out    = "dist/release"
	public = "relay/public"
)

type file struct {
	name string
	mode int64
	data []byte
}

func git(args ...string) string {
	b, err := exec.Command("git", args...).Output()
	if err != nil {
		log.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(b))
}

var unsigned bool

// program is what is handed out for a system.
func program(goos, arch string) []byte {
	if goos != "darwin" || unsigned {
		return build(goos, arch)
	}
	b, err := signedMac(arch)
	if err != nil {
		log.Fatal(err)
	}
	return b
}

func build(goos, arch string) []byte {
	path := filepath.Join("dist", "program")
	defer os.Remove(path)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-modfile", modfile(), "-o", path, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+arch)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		log.Fatalf("%s/%s: %v", goos, arch, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	return b
}

func writeZip(w io.Writer, dir string, files []file, at time.Time) error {
	z := zip.NewWriter(w)
	for _, f := range files {
		h := &zip.FileHeader{Name: dir + "/" + f.name, Method: zip.Deflate, Modified: at}
		h.SetMode(os.FileMode(f.mode))
		e, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := e.Write(f.data); err != nil {
			return err
		}
	}
	return z.Close()
}

func writeTar(w io.Writer, dir string, files []file, at time.Time) error {
	g := gzip.NewWriter(w)
	t := tar.NewWriter(g)
	for _, f := range files {
		h := &tar.Header{Name: path.Join(dir, f.name), Mode: f.mode, Size: int64(len(f.data)), ModTime: at}
		if err := t.WriteHeader(h); err != nil {
			return err
		}
		if _, err := t.Write(f.data); err != nil {
			return err
		}
	}
	if err := t.Close(); err != nil {
		return err
	}
	return g.Close()
}

// forRelay writes the script and the programs it fetches. The script knows their sums, so one that is damaged, or
// from another build, is not run. The Worker puts its own address in place of @RELAY@.
func forRelay() error {
	if git("status", "--porcelain") != "" {
		log.Print("note: there are changes that are not committed; the programs will say so")
	}
	var sums []string
	for _, on := range [][2]string{{"linux", "linux"}, {"mac", "darwin"}, {"windows", "windows"}} {
		for _, arch := range []string{"amd64", "arm64"} {
			name, nlink := "nlink-"+on[0]+"-"+arch, program(on[1], arch)
			var b bytes.Buffer
			g, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
			g.Write(nlink)
			if err := g.Close(); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(public, name+".gz"), b.Bytes(), 0o644); err != nil {
				return err
			}
			sums = append(sums, fmt.Sprintf("%x  %s", sha256.Sum256(nlink), name))
			fmt.Printf("%s.gz  %d KB\n", name, b.Len()/1000)
		}
	}
	// Not under the names they are asked for by, or they would be served without going through the Worker.
	for name, script := range map[string]string{"join.sh": joinScript, "join-windows.ps1": joinPowerShell} {
		if err := os.WriteFile(filepath.Join(public, name), []byte(withSums(script, sums)), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func withSums(script string, sums []string) string {
	// Checked out on Windows it may have CRLF, which sh cannot read.
	return strings.ReplaceAll(strings.ReplaceAll(script, "\r\n", "\n"), "@SUMS@", strings.Join(sums, "\n"))
}

// forPeople writes the archives. What people report must lead back to a commit, so everything has to be in one.
func forPeople() error {
	if git("status", "--porcelain") != "" {
		return errors.New("there are changes that are not committed")
	}
	at, err := time.Parse(time.RFC3339, git("log", "-1", "--format=%cI"))
	if err != nil {
		return err
	}
	version := at.UTC().Format("2006.01.02") + "-" + git("rev-parse", "--short=7", "HEAD") // as in version.go
	var papers [2][]byte
	for i, name := range []string{"LICENSE", noticesFile} {
		if papers[i], err = os.ReadFile(name); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	linux := map[string][]byte{"amd64": build("linux", "amd64"), "arm64": build("linux", "arm64")}
	mac := map[string][]byte{"amd64": program("darwin", "amd64"), "arm64": program("darwin", "arm64")}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		for _, arch := range []string{"amd64", "arm64"} {
			system := map[string]string{"darwin": "mac"}[goos]
			if system == "" {
				system = goos
			}
			name, text, ext := "nlink", readme, ".tar.gz"
			nlink, write := linux[arch], writeTar
			if goos == "darwin" {
				nlink = mac[arch]
			}
			if goos == "windows" {
				nlink = program(goos, arch)
				name, text, ext, write = "nlink.exe", strings.ReplaceAll(readme, "\n", "\r\n"), ".zip", writeZip
			}
			dir := "naviitunnel-" + version + "-" + system + "-" + arch
			f, err := os.Create(filepath.Join(out, dir+ext))
			if err != nil {
				return err
			}
			err = write(f, dir, []file{
				{name, 0o755, nlink},
				{"nlink-linux-amd64", 0o755, linux["amd64"]},
				{"nlink-linux-arm64", 0o755, linux["arm64"]},
				{"nlink-mac-amd64", 0o755, mac["amd64"]},
				{"nlink-mac-arm64", 0o755, mac["arm64"]},
				{"README.txt", 0o644, []byte(text)},
				{"LICENSE.txt", 0o644, papers[0]},
				{noticesFile, 0o644, papers[1]},
				{"VERSION.txt", 0o644, []byte(version + "\n")},
			}, at)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			fmt.Println(f.Name())
		}
	}
	return nil
}

// more holds what only the repository of NaviiTunnel itself can make.
var more = map[string]func() error{}

func main() {
	log.SetFlags(0)
	if err := os.Chdir(git("rev-parse", "--show-toplevel")); err != nil {
		log.Fatal(err)
	}
	args := os.Args[1:]
	if n := len(args); n > 0 && args[n-1] == "--unsigned" {
		unsigned, args = true, args[:n-1]
	}
	var err error
	switch strings.Join(args, " ") {
	case "":
		err = forPeople()
	case "relay":
		err = forRelay()
	case "mac":
		err = forMac()
	case "quic":
		modfile()
	case "notices":
		var text string
		if text, err = makeNotices(); err == nil {
			err = os.WriteFile(noticesFile, []byte(text), 0o644)
		}
	default:
		err = errors.New("usage: go run ./release [relay | mac | quic | notices] [--unsigned]")
		if make := more[strings.Join(args, " ")]; make != nil {
			err = make()
		}
	}
	if err != nil {
		log.Fatal(err)
	}
}
