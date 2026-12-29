//go:build !windows

package main

import "errors"

// tasks is only used on Windows.
type tasks struct{ keeper }

// endTogether is the services' own work elsewhere.
func endTogether() error { return nil }

func needSSHD(string) (string, error) { return findSSHD() }

func supervise([]string) error { return errors.New("supervise is for Windows") }
