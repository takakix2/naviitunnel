package main

// Most PCs with Windows have ssh but no sshd, and adding Windows' own takes an administrator. Microsoft also publishes
// it as plain files. nlink gets those from there, in this one version, for itself alone: nothing is installed.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

const opensshURL = "https://github.com/PowerShell/Win32-OpenSSH/releases/download/10.4.0.0p1-Preview/"

var opensshZips = map[string]struct{ name, sum string }{
	"amd64": {"OpenSSH-Win64", "b67ff8becd203502190ec42ac7787c24c2cd3325ed7700485fe7a1c83d2a7957"},
	"arm64": {"OpenSSH-ARM64", "d2b1928225479fec9e0c938f527fdb5ed676446cca1bbcc5af84aca1f272842e"},
}

// sshd.exe is last: findSSHD looks for it, so it must not be there without the others.
var opensshFiles = []string{"LICENSE.txt", "NOTICE.txt", "libcrypto.dll", "ssh-shellhost.exe", "sshd-session.exe", "sshd-auth.exe", "sshd.exe"}

func needSSHD(dir string) (string, error) {
	if p, err := findSSHD(); err == nil {
		return p, nil
	}
	from, ok := opensshZips[runtime.GOARCH]
	if !ok {
		return "", errors.New("sshd is not installed on this machine")
	}
	fmt.Fprintln(os.Stderr, "Getting OpenSSH from Microsoft...")
	b, err := download(opensshURL + from.name + ".zip")
	if err == nil {
		err = unpackSSHD(b, from.sum, from.name, filepath.Join(dir, "openssh"))
	}
	if err != nil {
		return "", fmt.Errorf("cannot get OpenSSH from Microsoft: %w", err)
	}
	return findSSHD()
}

func download(address string) ([]byte, error) {
	b, status, err := get(context.Background(), address, 64<<20)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("the server answered %d", status)
	}
	return b, err
}

func unpackSSHD(b []byte, sum, folder, to string) error {
	if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != sum {
		return errors.New("it is not the file that was expected")
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for _, name := range opensshFiles {
		i := slices.IndexFunc(z.File, func(f *zip.File) bool { return f.Name == folder+"/"+name })
		if i < 0 {
			return fmt.Errorf("%s is missing in it", name)
		}
		f, err := z.File[i].Open()
		if err != nil {
			return err
		}
		text, err := io.ReadAll(f)
		f.Close()
		if err == nil {
			err = os.WriteFile(filepath.Join(to, name), text, 0o700)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
