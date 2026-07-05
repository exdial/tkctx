package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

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

type kubernetesConfigDocument struct {
	Contexts []struct {
		Name string `yaml:"name"`
	} `yaml:"contexts"`
}

type talosConfigDocument struct {
	Contexts map[string]yaml.Node `yaml:"contexts"`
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
	contexts := contextList{Contexts: contextGroups{
		Talos: make([]string, 0),
		Kube:  make([]string, 0),
	}}

	kubeNames, err := loadKubernetesContextNames(filepath.Join(home, ".kube", "config"))
	if err != nil {
		return contextList{}, err
	}
	contexts.Contexts.Kube = append(contexts.Contexts.Kube, kubeNames...)

	talosNames, err := loadTalosContextNames(filepath.Join(home, ".talos", "config"))
	if err != nil {
		return contextList{}, err
	}
	contexts.Contexts.Talos = append(contexts.Contexts.Talos, talosNames...)
	return contexts, nil
}

func loadKubernetesContextNames(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	var document kubernetesConfigDocument
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	names := make([]string, 0, len(document.Contexts))
	for _, context := range document.Contexts {
		if context.Name == "" {
			return nil, fmt.Errorf("parse %s: each Kubernetes context must have a non-empty name", path)
		}
		names = append(names, context.Name)
	}
	return names, nil
}

func loadTalosContextNames(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	var document talosConfigDocument
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	names := make([]string, 0, len(document.Contexts))
	for name := range document.Contexts {
		if name == "" {
			return nil, fmt.Errorf("parse %s: each Talos context must have a non-empty name", path)
		}
		names = append(names, name)
	}
	return names, nil
}
