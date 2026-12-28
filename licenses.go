package main

import (
	_ "embed"
	"fmt"
	"io"
)

//go:embed LICENSE
var license string

// What nlink is made with, and the terms that ask to be handed on with it. Made by  go run ./release notices .
//
//go:embed THIRD-PARTY-NOTICES.txt
var notices string

func licenses(out io.Writer) {
	fmt.Fprintf(out, "%s\n%s", license, notices)
}
