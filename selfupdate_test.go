package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/blake2b"
)

func signUpdate(key ed25519.PrivateKey, file []byte, name string) string {
	b64 := base64.StdEncoding.EncodeToString
	sum := blake2b.Sum512(file)
	sig, comment := ed25519.Sign(key, sum[:]), "timestamp:1\tfile:"+name
	return b64([]byte("untrusted comment: x\n" + b64(append([]byte("ED12345678"), sig...)) + "\ntrusted comment: " + comment + "\n" +
		b64(ed25519.Sign(key, append(sig[:64:64], comment...))) + "\n"))
}

func testUpdateKey(t *testing.T) ed25519.PrivateKey {
	public, private, _ := ed25519.GenerateKey(nil)
	was := updateKey
	t.Cleanup(func() { updateKey = was })
	updateKey = base64.StdEncoding.EncodeToString(append([]byte("Ed12345678"), public...))
	return private
}

func TestOnlyWhatWeSignedIsInstalled(t *testing.T) {
	key := testUpdateKey(t)
	_, other, _ := ed25519.GenerateKey(nil)
	file := []byte("program")
	good := signUpdate(key, file, "a_0.3.0")
	if err := checkSignature(file, "a_0.3.0", good); err != nil {
		t.Fatal(err)
	}
	text, _ := base64.StdEncoding.DecodeString(good)
	renamed := base64.StdEncoding.EncodeToString(bytes.Replace(text, []byte("a_0.3.0"), []byte("a_0.4.0"), 1))
	for what, err := range map[string]error{
		"another file":        checkSignature([]byte("Program"), "a_0.3.0", good),
		"an older one":        checkSignature(file, "a_0.4.0", good),
		"a changed name":      checkSignature(file, "a_0.4.0", renamed),
		"somebody else's key": checkSignature(file, "a_0.3.0", signUpdate(other, file, "a_0.3.0")),
		"nothing":             checkSignature(file, "a_0.3.0", ""),
		"half of it":          checkSignature(file, "a_0.3.0", good[:80]),
	} {
		if err == nil {
			t.Error(what, "was taken")
		}
	}
}

// What the tool that signs our releases writes, for the key that is built in.
func TestTheRealSignerIsUnderstood(t *testing.T) {
	file, err := os.ReadFile("testdata/signed.txt")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile("testdata/signed.txt.sig")
	if err != nil {
		t.Fatal(err)
	}
	if err := checkSignature(file, "signed.txt", strings.TrimSpace(string(sig))); err != nil {
		t.Fatal(err)
	}
}

func TestNewerThan(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.10.0", "0.9.9", true}, {"0.2.0", "0.2.0", false}, {"0.1.9", "0.2.0", false}, {"1.0.0", "0.9.9", true}} {
		if got, err := newerThan(c.a, c.b); err != nil || got != c.want {
			t.Errorf("%s over %s: %v %v", c.a, c.b, got, err)
		}
	}
	for _, bad := range []string{"", "1.2", "1.2.x", "1.2.3.4", "1.-2.3"} {
		if _, err := newerThan(bad, "0.1.0"); err == nil {
			t.Errorf("%q is a version", bad)
		}
	}
}

// The program updates itself, from a server that stands in for ours.
func TestUpdateSelf(t *testing.T) {
	key := testUpdateKey(t)
	home := t.TempDir()
	bin := filepath.Join(home, ".nlink", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	own := filepath.Base(programPath(""))
	var archive []byte
	version := "0.0.3"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a.tar.gz" {
			w.Write(archive)
			return
		}
		if r.URL.Path != "/"+platform()+"/latest.json" {
			t.Error(r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"version": version, "platforms": map[string]any{platform(): map[string]string{
			"url": "http://" + r.Host + "/a.tar.gz", "signature": signUpdate(key, archive, archiveName("0.0.3", platform()))}}})
	}))
	defer srv.Close()
	build := func(version, to string) {
		cmd := exec.Command("go", "build", "-ldflags=-X main.release="+version+" -X main.updatesURL="+srv.URL+" -X main.updateKey="+updateKey, "-o", to, ".")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	next := filepath.Join(t.TempDir(), own)
	build("0.0.2", filepath.Join(bin, own))
	build("0.0.3", next)
	program, err := os.ReadFile(next)
	if err != nil {
		t.Fatal(err)
	}
	pack := func(names ...string) {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		for _, name := range names {
			data := []byte("new " + name)
			if name == own {
				data = program
			}
			w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data))})
			w.Write(data)
		}
		w.Close()
		z.Close()
		archive = b.Bytes()
	}
	run := func(args ...string) string {
		cmd := exec.CommandContext(context.Background(), filepath.Join(bin, own), args...)
		cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "LC_ALL=C", "LANG=C", "NLINK_LANG=en")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	is := func(want string) {
		t.Helper()
		if got := run("version"); !strings.HasPrefix(got, "nlink "+want+" ") {
			t.Errorf("it is %s", got)
		}
	}

	pack(programFiles()[:4]...)
	t.Log(run("update"))
	is("0.0.2") // the archive had not all of it
	pack(append(programFiles(), "LICENSE.txt")...)
	version = "0.0.4"
	t.Log(run("update"))
	is("0.0.2") // an older one was passed off as 0.0.4
	version = "0.0.3"
	t.Log(run("update"))
	is("0.0.3")
	if b, _ := os.ReadFile(filepath.Join(bin, "nlink-mac-arm64")); string(b) != "new nlink-mac-arm64" {
		t.Errorf("beside it is %q", b)
	}
	t.Log(run("update"))
	is("0.0.3")
	left, _ := os.ReadDir(bin)
	most := len(programFiles())
	if runtime.GOOS == "windows" {
		most++ // the old one, which ran until the end
	}
	if len(left) > most {
		t.Errorf("left behind: %v", left)
	}
}
