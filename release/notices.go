package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const noticesFile = "THIRD-PARTY-NOTICES.txt"

const noticesHead = `Third-party notices for nlink

nlink itself is under the terms in LICENSE. The programs also contain what is listed here, under its own terms.
This file is made by  go run ./release notices  from what the programs for all systems are built with.
`

// Said of a module besides its license.
var remarks = map[string]string{
	"github.com/quic-go/quic-go":             "changed in the programs we hand out: see release/quic.go",
	"golang.org/x/crypto/x509roots/fallback": "holds the certificates of the certification authorities that Mozilla trusts",
}

type goPackage struct {
	ImportPath, Dir string
	Standard        bool
	GoFiles, SFiles []string
	Module          *struct {
		Path, Version, Dir string
		Main               bool
	}
}

// builtWith lists the packages that are in the programs, whatever system they are for.
func builtWith() ([]goPackage, error) {
	var all []goPackage
	for _, goos := range []string{"linux", "darwin", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			cmd := exec.Command("go", "list", "-deps", "-json=ImportPath,Dir,Standard,GoFiles,SFiles,Module", ".")
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+arch)
			b, err := cmd.Output()
			if err != nil {
				return nil, err
			}
			for d := json.NewDecoder(bytes.NewReader(b)); ; {
				var p goPackage
				if err := d.Decode(&p); err == io.EOF {
					break
				} else if err != nil {
					return nil, err
				}
				all = append(all, p)
			}
		}
	}
	return all, nil
}

// makeNotices writes the list, with each license once.
func makeNotices() (string, error) {
	all, err := builtWith()
	if err != nil {
		return "", err
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return "", err
	}
	const std = "the Go runtime and standard library"
	dirs := map[string]string{std: strings.TrimSpace(string(root))}
	within := map[string][]string{} // notices of others inside all that, and the packages they are in
	seen := map[string]bool{}
	for _, p := range all {
		if p.Module != nil && p.Module.Main {
			continue
		}
		if p.Module != nil {
			dirs[p.Module.Path+" "+p.Module.Version] = p.Module.Dir
		}
		for _, f := range slices.Concat(p.GoFiles, p.SFiles) {
			f = filepath.Join(p.Dir, f)
			if seen[f] {
				continue
			}
			seen[f] = true
			b, err := os.ReadFile(f)
			if err != nil {
				return "", err
			}
			found := othersNotices(string(b))
			if len(found) == 0 && othersCopyright(string(b)) {
				return "", fmt.Errorf("%s: someone's copyright is in it, in a form that othersNotices does not know", f)
			}
			for _, n := range found {
				if !slices.Contains(within[n], p.ImportPath) {
					within[n] = append(within[n], p.ImportPath)
				}
			}
		}
	}
	under := map[string][]string{} // license text, and what is under it
	for name, dir := range dirs {
		text, err := licenseIn(dir)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		if r := remarks[strings.Fields(name)[0]]; r != "" {
			name += "\n    (" + r + ")"
		}
		under[text] = append(under[text], name)
	}
	var parts []string
	for text, names := range under {
		slices.Sort(names)
		parts = append(parts, strings.Join(names, "\n")+"\n\n"+text)
	}
	slices.Sort(parts)
	var inside []string
	for text, where := range within {
		slices.Sort(where)
		inside = append(inside, "parts of "+strings.Join(where, ", ")+"\n\n"+text+"\n")
	}
	slices.Sort(inside)
	line := "\n" + strings.Repeat("-", 78) + "\n\n"
	return noticesHead + line + strings.Join(append(parts, inside...), line), nil
}

// licenseIn reads the license of a module, and its other papers of that kind should it get any we do not know.
func licenseIn(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var text string
	for _, e := range entries {
		switch name := strings.ToUpper(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))); name {
		case "LICENSE":
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return "", err
			}
			text += strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")) + "\n"
		case "NOTICE", "COPYING", "LICENCE", "COPYRIGHT":
			return "", errors.New("has a " + e.Name() + ": look at it, and at this function")
		}
	}
	if text == "" {
		return "", errors.New("has no license file")
	}
	return text, nil
}

var (
	termsLine = regexp.MustCompile(`(?i)copyright|permission|redistribut|warrant|licen[sc]e|disclaim|this software|software in this|be used freely`)
	copyright = regexp.MustCompile(`(?i)copyright (\(c\)|©|\d)`)
	ruler     = regexp.MustCompile(`^[=\-*]{5,}$`)
)

// othersCopyright reports whether anyone but Go's authors has a copyright line in the text.
func othersCopyright(text string) bool {
	for l := range strings.Lines(text) {
		if copyright.MatchString(l) && !strings.Contains(l, "The Go Authors") {
			return true
		}
	}
	return false
}

// othersNotices finds, in the comments of a file, what someone other than Go's authors asks to be kept: from the
// paragraph with their copyright on, as long as it goes on about the terms.
func othersNotices(source string) []string {
	var found []string
	var paragraphs [][]string
	end := func() {
		for i := 0; i < len(paragraphs); i++ {
			first := strings.Join(paragraphs[i], "\n")
			if !othersCopyright(first) {
				continue
			}
			text := first
			for i+1 < len(paragraphs) && termsLine.MatchString(strings.Join(paragraphs[i+1], "\n")) {
				i++
				text += "\n\n" + strings.Join(paragraphs[i], "\n")
			}
			found = append(found, text)
		}
		paragraphs = nil
	}
	var now []string
	for l := range strings.Lines(source) {
		c, isComment := strings.CutPrefix(strings.TrimSpace(l), "//")
		c = strings.TrimSpace(c)
		blank := c == "" || ruler.MatchString(c)
		if isComment && !blank {
			now = append(now, c)
			continue
		}
		if now != nil {
			paragraphs = append(paragraphs, now)
			now = nil
		}
		if !isComment {
			end()
		}
	}
	if now != nil {
		paragraphs = append(paragraphs, now)
	}
	end()
	return found
}
