package main

import "io/fs"

func inode(fs.FileInfo) string { return "" } // only launchd asks
