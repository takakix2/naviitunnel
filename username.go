package main

// The name to log in as. On Windows it is often not ASCII. The rosters that are out there, and every nlink that reads
// them, only know ASCII, and one bad entry makes the whole roster unreadable. So it is written down as domain names
// are, xn--..., and only becomes itself again for ssh and for people. An older nlink cannot log in there, but reads on.

import (
	"errors"
	"fmt"
	"os/user"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

// userName is whose computer this is, for people. Windows says COMPUTER\name.
func userName() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username[strings.LastIndexByte(u.Username, '\\')+1:], nil
}

// writeUser returns the name as it is written down.
func writeUser(name string) (string, error) {
	if validUser.MatchString(name) {
		return name, nil
	}
	if strings.ContainsFunc(name, unicode.IsSpace) {
		return "", fmt.Errorf("the user name %q has a space in it, and nlink cannot log in with that. Use another user of this computer", name)
	}
	if plainUser(name) {
		if s, err := idna.Punycode.ToASCII(name); err == nil && unixUser.MatchString(s) && readUser(s) == name {
			return s, nil
		}
	}
	return "", fmt.Errorf("nlink cannot log in with the user name %q. Use another user of this computer", name)
}

// readUser is the opposite. What is not one of ours stays as it is.
func readUser(s string) string {
	if !strings.Contains(s, "xn--") {
		return s
	}
	if name, err := idna.Punycode.ToUnicode(s); err == nil && plainUser(name) {
		return name
	}
	return s
}

// plainUser has only letters of any language and what a name may have besides. It may come from somebody else, and goes
// to ssh and to the screen.
func plainUser(name string) bool {
	for i, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && (i == 0 || !unicode.IsMark(r) && r != '.' && r != '-') {
			return false
		}
	}
	return name != ""
}

var errNoUser = errors.New("unexpected reply: no usable host key or user")
