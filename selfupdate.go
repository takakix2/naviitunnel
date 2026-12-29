package main

// Bringing the nlink of this computer up to date. What there is to have is announced in a file like those of our apps,
// at updates.navii.online. The archive it names is signed with a key that no server has.

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/blake2b"
)

// Set by the linker for tests only.
var (
	updatesURL = "https://updates.navii.online/naviitunnel"
	updateKey  = "RWQWgigxnFdxaYu/ZpS10a0JFPzZwZjdazD+uIzTl2ZgR0Ao3ar5vXsB" // minisign's form
)

// newRelease is one that is newer than this program.
type newRelease struct {
	Version   string `json:"version"`
	url       string
	signature string // the text of a minisign signature file, in base64
}

// platform is what the announcements call this kind of computer.
func platform() string {
	return runtime.GOOS + "-" + cmp.Or(map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH], runtime.GOARCH)
}

// archiveName has the version in it, so that an old archive cannot be passed off as a new one: the name is signed too.
func archiveName(version, platform string) string {
	return "naviitunnel_" + version + "_" + platform + ".update.tar.gz"
}

func parseRelease(s string) (n [3]int, err error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return n, fmt.Errorf("%q is no version", s)
	}
	for i, p := range parts {
		if n[i], err = strconv.Atoi(p); err != nil || n[i] < 0 {
			return n, fmt.Errorf("%q is no version", s)
		}
	}
	return n, nil
}

func newerThan(a, b string) (bool, error) {
	x, err := parseRelease(a)
	if err != nil {
		return false, err
	}
	y, err := parseRelease(b)
	if err != nil {
		return false, err
	}
	return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]), cmp.Compare(x[2], y[2])) > 0, nil
}

// get gives up when nothing comes for a while, however long all of it takes.
func get(ctx context.Context, url string, most int64) ([]byte, int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	const patience = 20 * time.Second
	idle := time.AfterFunc(patience, cancel)
	defer idle.Stop()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, 0, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	var b bytes.Buffer
	for {
		n, err := io.CopyN(&b, res.Body, 64<<10)
		if n > 0 {
			idle.Reset(patience)
		}
		if int64(b.Len()) > most {
			return nil, 0, errors.New("it is larger than it can be")
		}
		if err == io.EOF {
			return b.Bytes(), res.StatusCode, nil
		}
		if err != nil {
			return nil, 0, err
		}
	}
}

// lookForRelease returns nil if there is none newer than this program.
func lookForRelease(ctx context.Context) (*newRelease, error) {
	b, status, err := get(ctx, updatesURL+"/"+platform()+"/latest.json", 1<<20)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound { // nothing was announced for this kind of computer
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("the server answered %d", status)
	}
	var said struct {
		Version   string `json:"version"`
		Platforms map[string]struct{ Signature, URL string }
	}
	if err := json.Unmarshal(b, &said); err != nil {
		return nil, err
	}
	newer, err := newerThan(said.Version, release)
	if err != nil || !newer {
		return nil, err
	}
	p, ok := said.Platforms[platform()]
	if !ok {
		return nil, nil
	}
	return &newRelease{Version: said.Version, url: p.URL, signature: p.Signature}, nil
}

var errSignature = errors.New("the download is not signed by us; nothing was changed")

// checkSignature takes a minisign signature of a file and of the name it was signed under.
func checkSignature(file []byte, name, signature string) error {
	text, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return errSignature
	}
	key, err := base64.StdEncoding.DecodeString(updateKey)
	if err != nil || len(key) != 42 {
		return errors.New("bad update key")
	}
	lines := strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
	if len(lines) < 4 {
		return errSignature
	}
	sig, err := base64.StdEncoding.DecodeString(lines[1])
	if err != nil || len(sig) != 74 || string(sig[:2]) != "ED" || !bytes.Equal(sig[2:10], key[2:10]) {
		return errSignature
	}
	comment, ok := strings.CutPrefix(lines[2], "trusted comment: ")
	both, err := base64.StdEncoding.DecodeString(lines[3])
	if !ok || err != nil {
		return errSignature
	}
	public, sum := ed25519.PublicKey(key[10:]), blake2b.Sum512(file)
	if !ed25519.Verify(public, sum[:], sig[10:]) || !ed25519.Verify(public, append(sig[10:74:74], comment...), both) {
		return errSignature
	}
	for part := range strings.SplitSeq(comment, "\t") {
		if part == "file:"+name {
			return nil
		}
	}
	return errSignature
}

// unpack writes the programs of an archive to dir. The one for this computer has a name of its own.
func unpack(archive []byte, dir string) error {
	z, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	missing := map[string]bool{}
	for _, name := range programFiles() {
		missing[name] = true
	}
	t := tar.NewReader(z)
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if !missing[h.Name] { // a licence, or what a later version has more
			continue
		}
		f, err := os.OpenFile(filepath.Join(dir, h.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, t)
		if err := cmp.Or(err, f.Close()); err != nil {
			return err
		}
		delete(missing, h.Name)
	}
	for name := range missing {
		return fmt.Errorf("the download has no %s", name)
	}
	return nil
}

// programFiles are what is installed: what  nlink add  puts on machines, and last the program for this computer.
func programFiles() []string {
	return []string{"nlink-linux-amd64", "nlink-linux-arm64", "nlink-mac-amd64", "nlink-mac-arm64", filepath.Base(programPath(""))}
}

// installedIn returns the folder that the install line made, if this program is the one there.
func installedIn() (string, error) {
	dir, err := linkDir()
	if err != nil {
		return "", err
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	now, err := os.Stat(self)
	if err != nil {
		return "", err
	}
	if there, err := os.Stat(programPath(dir)); err != nil || !os.SameFile(now, there) {
		line := "curl -fsSL " + hostedRelay + "/install | sh"
		if runtime.GOOS == "windows" {
			line = `iex "& { $(irm ` + hostedRelay + `/install.ps1) }"`
		}
		return "", fmt.Errorf("this nlink is not the one in ~/.nlink/bin, so it is left as it is. This installs the new one:\n\n  %s", line)
	}
	return filepath.Dir(programPath(dir)), nil
}

// fetchRelease downloads a release into a new folder in bin, and sees that it runs here.
func fetchRelease(ctx context.Context, r *newRelease, bin string) (next string, err error) {
	archive, status, err := get(ctx, r.url, 200<<20)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("the server answered %d", status)
	}
	if err != nil {
		return "", fmt.Errorf("could not download it: %w", err)
	}
	if err := checkSignature(archive, archiveName(r.Version, platform()), r.signature); err != nil {
		return "", err
	}
	if next, err = os.MkdirTemp(bin, ".new-"); err != nil {
		return "", err
	}
	if err = unpack(archive, next); err == nil {
		var out []byte
		out, err = exec.CommandContext(ctx, filepath.Join(next, filepath.Base(programPath(""))), "version").Output()
		if err != nil || !strings.Contains(string(out), " "+r.Version+" ") {
			err = errors.Join(errors.New("the new program does not run here"), err)
		}
	}
	if err != nil {
		os.RemoveAll(next)
		return "", err
	}
	return next, nil
}

// renew is run on a machine with Windows, by whoever updates it from afar. It is replace and what comes before that: the
// machine gets the program itself.
func renew(ctx context.Context, out io.Writer) error {
	say := func(a updateReply) {
		b, _ := json.Marshal(a)
		out.Write(append(b, '\n'))
	}
	sum, err := prepareRenewing(ctx)
	if err != nil {
		say(updateReply{Error: err.Error()})
		return err
	}
	say(updateReply{Done: true, Sum: sum})
	if sum == "" {
		return nil
	}
	time.Sleep(500 * time.Millisecond) // for the answer to get there
	return services.restart(serveUnit)
}

// prepareRenewing returns "" if there is nothing newer.
func prepareRenewing(ctx context.Context) (sum string, err error) {
	dir, err := linkDir()
	if err != nil {
		return "", err
	}
	if !services.active(serveUnit) {
		return "", errNotAService
	}
	r, err := lookForRelease(ctx)
	if err != nil {
		return "", fmt.Errorf("could not see whether there is a newer version: %w", err)
	}
	if r == nil {
		return "", nil
	}
	now := programPath(dir)
	next, err := fetchRelease(ctx, r, filepath.Dir(now))
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(next)
	files := programFiles()
	own := filepath.Join(next, files[len(files)-1])
	b, err := os.ReadFile(own)
	if err != nil {
		return "", err
	}
	if sum, err = sumOf(bytes.NewReader(b)); err != nil {
		return "", err
	}
	if err := services.undoLater(now+".prev", now, serveUnit); err != nil {
		return "", fmt.Errorf("it may be being updated right now: %w", err)
	}
	for _, name := range files[:len(files)-1] {
		if err = moveOver(filepath.Join(next, name), filepath.Join(filepath.Dir(now), name), next); err != nil {
			break
		}
	}
	if err == nil {
		err = os.Rename(now, now+".prev")
	}
	if err == nil {
		if err = os.Rename(own, now); err != nil {
			os.Rename(now+".prev", now)
		}
	}
	if err != nil {
		services.keep()
		return "", err
	}
	return sum, nil
}

// updateSelf puts a newer release in the place of this program, and of those beside it.
func updateSelf(ctx context.Context, r *newRelease) error {
	bin, err := installedIn()
	if err != nil {
		return err
	}
	dir := filepath.Dir(bin)
	if throughRelay(os.Getenv("SSH_CONNECTION"), ownPort(dir)) { // it would end this very login, halfway
		return errors.New("this login came through nlink itself. Update this machine from your own computer: nlink update NAME")
	}
	next, err := fetchRelease(ctx, r, bin)
	if err != nil {
		return err
	}
	defer os.RemoveAll(next)
	for _, name := range programFiles() {
		if err := moveOver(filepath.Join(next, name), filepath.Join(bin, name), next); err != nil {
			return err
		}
	}
	if !services.active(serveUnit) {
		return nil
	}
	unit := serveUnit
	if hasSwitch(dir) {
		unit = switchUnit
	}
	return services.restart(unit)
}

// moveOver replaces a program that may be running. Windows only lets one be moved away then; what is left of it goes
// when the next one comes.
func moveOver(from, to, next string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(from, to)
	}
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(to), ".new-*.old"))
	for _, path := range old {
		os.Remove(path)
	}
	away := next + "-" + filepath.Base(to) + ".old"
	if err := os.Rename(to, away); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		os.Rename(away, to)
		return err
	}
	os.Remove(away)
	return nil
}

// ownRelay tells whether this computer uses a relay of its owner's: that one hands out its own programs, or none.
func ownRelay() bool {
	c, err := loadConfig()
	return err == nil && c.Relay != hostedRelay
}
