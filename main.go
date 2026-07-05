package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

const programName = "tkctx"

const helpText = `tkctx switches Kubernetes and Talos contexts together.

Usage:
  tkctx
  tkctx <context>

With no arguments, tkctx prints all discovered contexts as YAML.
`

type contextGroups struct {
	Talos []string `yaml:"talos"`
	Kube  []string `yaml:"kube"`
}

type contextList struct {
	Contexts contextGroups `yaml:"contexts"`
}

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
		contexts, err := discoverContexts(home)
		if err != nil {
			return err
		}
		encoder := yaml.NewEncoder(stdout)
		encoder.SetIndent(2)
		if err := encoder.Encode(contexts); err != nil {
			return fmt.Errorf("write context list: %w", err)
		}
		return encoder.Close()
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help"):
		_, err := io.WriteString(stdout, helpText)
		return err
	default:
		return errors.New("usage: tkctx [<context>]")
	}
}

func discoverContexts(home string) (contextList, error) {
	return contextList{Contexts: contextGroups{
		Talos: make([]string, 0),
		Kube:  make([]string, 0),
	}}, nil
}
