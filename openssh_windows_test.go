package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyTheExpectedOpenSSHIsUnpacked(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range append([]string{"../evil.exe", "ssh.exe"}, opensshFiles...) {
		f, _ := z.Create("X/" + name)
		f.Write([]byte(name))
	}
	z.Close()
	sum := sha256.Sum256(b.Bytes())
	good, to := hex.EncodeToString(sum[:]), filepath.Join(t.TempDir(), "openssh")
	if err := unpackSSHD(append(b.Bytes(), 0), good, "X", to); err == nil {
		t.Fatal("a changed file was unpacked")
	}
	if _, err := os.Stat(to); err == nil {
		t.Fatal("something was written")
	}
	if err := unpackSSHD(b.Bytes(), good, "X", to); err != nil {
		t.Fatal(err)
	}
	if all, _ := os.ReadDir(to); len(all) != len(opensshFiles) {
		t.Fatalf("%v", all)
	}
}

func TestATaskIsReadableWhateverTheNamesAre(t *testing.T) {
	x := taskXML(`PC\山田 & "co"`, `C:\Users\山田 太郎\.nlink\bin\nlink.exe`, "supervise", "--home", `C:\Users\山田 太郎`)
	for _, want := range []string{"PC\\山田 &amp; &#34;co&#34;", "--headless &#34;C:\\Users\\山田 太郎\\.nlink\\bin\\nlink.exe&#34; supervise --home &#34;C:\\Users\\山田 太郎&#34;"} {
		if !bytes.Contains([]byte(x), []byte(want)) {
			t.Errorf("no %s in\n%s", want, x)
		}
	}
	if b := forWindows("a\n"); !bytes.Equal(b, []byte{0xff, 0xfe, 'a', 0, '\r', 0, '\n', 0}) {
		t.Errorf("%x", b)
	}
}
