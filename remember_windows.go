package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The passphrase is kept encrypted for this Windows user (DPAPI) in a volatile registry key, which is never written
// to disk and is gone after logging out. ssh gets it by running this program as its SSH_ASKPASS.

const askpassMark = "NLINK_ASKPASS"

var (
	rememberKey  = `Software\nlink-session` // tests use another
	regCreateKey = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW")
)

func canRemember() bool { return true }

func remember(_ any, pass string) error {
	path, err := syscall.UTF16PtrFromString(rememberKey)
	if err != nil {
		return err
	}
	const volatile = 1
	var h syscall.Handle
	if r, _, _ := regCreateKey.Call(uintptr(registry.CURRENT_USER), uintptr(unsafe.Pointer(path)), 0, 0, volatile,
		registry.SET_VALUE, 0, uintptr(unsafe.Pointer(&h)), 0); r != 0 {
		return syscall.Errno(r)
	}
	k := registry.Key(h)
	defer k.Close()
	sealed, err := dpapi([]byte(pass), true)
	if err != nil {
		return err
	}
	return k.SetBinaryValue("passphrase", sealed)
}

func recall() (string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, rememberKey, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	sealed, _, err := k.GetBinaryValue("passphrase")
	if err != nil {
		return "", false
	}
	b, err := dpapi(sealed, false)
	return string(b), err == nil
}

// remembered tells whether the passphrase kept is the one that opens the key now at path.
func remembered(_ string, opens func(string) (any, bool)) bool {
	pass, ok := recall()
	if ok {
		_, ok = opens(pass)
	}
	return ok
}

func dpapi(b []byte, seal bool) ([]byte, error) {
	if len(b) == 0 {
		return nil, windows.ERROR_INVALID_DATA
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

func askpassEnv() []string {
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	return []string{"SSH_ASKPASS=" + self, "SSH_ASKPASS_REQUIRE=force", "DISPLAY=:0", askpassMark + "=1"}
}

// answerSSH prints the passphrase if ssh is what started this program, to ask for exactly that. The ProxyCommand
// inherits the same environment, so the mark alone is not enough.
func answerSSH(args []string) bool {
	if os.Getenv(askpassMark) == "" || len(args) != 1 || !strings.HasPrefix(args[0], "Enter passphrase for ") {
		return false
	}
	pass, ok := recall()
	if !ok {
		os.Exit(1)
	}
	fmt.Println(pass)
	return true
}
