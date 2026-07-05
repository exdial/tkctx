package main

import (
	"errors"
	"fmt"
	"io"
	"os"
)

const programName = "tkctx"

const helpText = `tkctx switches Kubernetes and Talos contexts together.

Usage:
  tkctx
  tkctx <context>
`

func main() {
	home, err := os.UserHomeDir()
	if err == nil {
		err = run(os.Args[1:], home, os.Stdout)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", programName, err)
		os.Exit(1)
	}
}

func run(args []string, home string, stdout io.Writer) error {
	switch {
	case len(args) == 0:
		_, err := io.WriteString(stdout, helpText)
		return err
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help"):
		_, err := io.WriteString(stdout, helpText)
		return err
	default:
		return errors.New("usage: tkctx [<context>]")
	}
}
