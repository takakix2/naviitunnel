package main

import (
	"bytes"
	"debug/buildinfo"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Where mac.sh leaves the Mac programs once Apple has notarized them. They hold the time they were signed at, so they
// cannot be made again: what the relay hands out and the archives have to be from the same run of it.
const macs = "dist/mac"

// forMac builds what mac.sh signs.
func forMac() error {
	if git("status", "--porcelain") != "" {
		return errors.New("there are changes that are not committed")
	}
	dir := filepath.Join(macs, "unsigned")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, arch := range []string{"amd64", "arm64"} {
		if err := os.WriteFile(filepath.Join(dir, "nlink-mac-"+arch), build("darwin", arch), 0o755); err != nil {
			return err
		}
	}
	return nil
}

// signedMac reads a Mac program that mac.sh made from this very commit.
func signedMac(arch string) ([]byte, error) {
	path := filepath.Join(macs, "nlink-mac-"+arch)
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w\nrun  sh release/mac.sh  on the Mac and bring dist/mac here, or give --unsigned", err)
	}
	if err := checkMac(b, arch, git("rev-parse", "HEAD")); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return b, nil
}

func checkMac(program []byte, arch, commit string) error {
	info, err := buildinfo.Read(bytes.NewReader(program))
	if err != nil {
		return err
	}
	has := map[string]string{}
	for _, s := range info.Settings {
		has[s.Key] = s.Value
	}
	if has["GOOS"] != "darwin" || has["GOARCH"] != arch {
		return fmt.Errorf("it is for %s/%s", has["GOOS"], has["GOARCH"])
	}
	if has["vcs.revision"] != commit || has["vcs.modified"] != "false" {
		return fmt.Errorf("it is not from this commit, but from %s: run  sh release/mac.sh  again", has["vcs.revision"])
	}
	if !signed(program) {
		return errors.New("it is not signed")
	}
	return nil
}

func signed(program []byte) bool {
	f, err := macho.NewFile(bytes.NewReader(program))
	if err != nil {
		return false
	}
	for _, l := range f.Loads {
		raw := l.Raw()
		if len(raw) < 16 || f.ByteOrder.Uint32(raw) != 0x1d { // LC_CODE_SIGNATURE
			continue
		}
		from, size := uint64(f.ByteOrder.Uint32(raw[8:])), uint64(f.ByteOrder.Uint32(raw[12:]))
		if from+size <= uint64(len(program)) && namesSigner(program[from:from+size]) {
			return true
		}
	}
	return false
}

// namesSigner tells a signature made with a certificate from the empty one that Go's linker puts in. Whether the
// certificate is good is for mac.sh to ask of macOS.
func namesSigner(signature []byte) bool {
	at := func(i uint64) uint64 {
		if i+4 > uint64(len(signature)) {
			return 0
		}
		return uint64(binary.BigEndian.Uint32(signature[i:]))
	}
	if at(0) != 0xfade0cc0 { // a "super blob": its length, a count, and that many pairs of kind and offset
		return false
	}
	for i := range min(at(8), 100) {
		if at(12+8*i) == 0x10000 { // the part with the certificates
			blob := at(16 + 8*i)
			return at(blob) == 0xfade0b01 && at(blob+4) > 8 // more than its own head
		}
	}
	return false
}
