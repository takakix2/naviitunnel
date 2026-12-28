package main

import (
	"runtime"
	"runtime/debug"
	"time"
)

// version leads back to the commit this was built from, as the names of the archives do (release/main.go).
func version() string {
	at, commit, changed := "", "", ""
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.time":
				at = s.Value
			case "vcs.revision":
				commit = s.Value
			case "vcs.modified":
				if s.Value == "true" {
					changed = "+changes"
				}
			}
		}
	}
	name := "unknown"
	if t, err := time.Parse(time.RFC3339, at); err == nil && len(commit) >= 7 {
		name = t.UTC().Format("2006.01.02") + "-" + commit[:7] + changed
	}
	return "nlink " + name + " " + runtime.GOOS + "/" + runtime.GOARCH
}
