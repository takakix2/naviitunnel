package main

import (
	"os"
	"strings"
	"testing"
)

func TestTheNoticesAreThoseOfWhatIsBuilt(t *testing.T) {
	t.Chdir("..")
	want, err := makeNotices()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(noticesFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(got), "\r\n", "\n") != want {
		t.Errorf("%s is old:  go run ./release notices", noticesFile)
	}
	for _, holder := range []string{"Coder", "quic-go authors", "The Go Authors", "fiat-crypto", "Moshier", "Sun Microsystems", "Lucent", "Vita Nuova"} {
		if !strings.Contains(want, holder) {
			t.Errorf("nothing from %s", holder)
		}
	}
}

func TestOthersNoticesAreFoundInComments(t *testing.T) {
	const terms = "Permission is granted to copy this software."
	for _, c := range []struct{ name, source, want string }{
		{"only Go's", "// Copyright 2009 The Go Authors. All rights reserved.\n// Use is governed by a license.\npackage x", ""},
		{"both in one", "// Copyright © 1999 Someone\n// Portions Copyright 2009 The Go Authors.\n//\n// " + terms + "\n//\n// It adds.\n",
			"Copyright © 1999 Someone\nPortions Copyright 2009 The Go Authors.\n\n" + terms},
		{"further down", "// Copyright 2009 The Go Authors.\n\npackage x\n\n// Copyright (c) 1993 Someone\n// ======\n// " + terms + "\n// ======\n// x, provided by you\nfunc f() {}",
			"Copyright (c) 1993 Someone\n\n" + terms},
	} {
		if got := strings.Join(othersNotices(c.source), "|"); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	if !othersCopyright("/* Copyright (c) 1993 Someone */") {
		t.Error("one in another kind of comment goes unseen")
	}
}
