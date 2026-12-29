package main

import (
	"encoding/xml"
	"io"
	"runtime"
	"strings"
	"testing"
)

func TestAgentIsAPropertyListWithTheCommandInIt(t *testing.T) {
	text := launchdAgent("/a & b", serveUnit, unlessDone, "/a & b/nlink", "serve", "--to", "127.0.0.1:2222")
	d := xml.NewDecoder(strings.NewReader(text))
	var said []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if c, ok := tok.(xml.CharData); ok && strings.TrimSpace(string(c)) != "" {
			said = append(said, string(c))
		}
	}
	all := strings.Join(said, "|")
	for _, want := range []string{"Label|online.navii.nlink.serve|", "|/a & b/nlink|serve|--to|127.0.0.1:2222|", "|HOME|/a & b|", "|KeepAlive|SuccessfulExit|"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is not in %q", want, all)
		}
	}
	if text := launchdAgent("/h", sshdUnit, always, "x"); strings.Contains(text, "SuccessfulExit") {
		t.Error("our sshd is to come back however it ended")
	}
}

func TestProgramForEverySystemThatCanBeAdded(t *testing.T) {
	uname, arch := "aarch64", "arm64" // another than this computer's, which would give its own program
	if runtime.GOARCH == arch {
		uname, arch = "x86_64", "amd64"
	}
	for system, want := range map[string]string{"Linux": "nlink-linux-" + arch, "Darwin": "nlink-mac-" + arch} {
		_, err := programFor(system, uname, "")
		if err == nil || !strings.Contains(err.Error(), want) { // nothing lies beside a test program
			t.Errorf("%s: %v", system, err)
		}
	}
}
