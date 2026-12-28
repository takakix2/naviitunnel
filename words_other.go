//go:build !windows

package main

import (
	"os/exec"
	"runtime"
	"strings"
)

func systemLanguage() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	locale, _ := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLocale").Output()
	return strings.TrimSpace(string(locale))
}
