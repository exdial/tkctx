package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const programName = "tkctx"

const helpText = `tkctx switches Kubernetes and Talos contexts together.

Usage:
  tkctx
  tkctx <context>
  tkctx completion <bash|zsh>

With no arguments, tkctx prints all discovered contexts as YAML.

🤖 Hail the robots!
`

const bashCompletion = `_tkctx_completion()
{
    local cur candidate
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"

    if (( COMP_CWORD == 1 )); then
        if [[ completion == "$cur"* ]]; then
            COMPREPLY+=("completion")
        fi

        while IFS= read -r candidate; do
            COMPREPLY+=("$candidate")
        done < <("${COMP_WORDS[0]}" __complete "$cur")
    elif (( COMP_CWORD == 2 )) && [[ "${COMP_WORDS[1]}" == completion ]]; then
        [[ bash == "$cur"* ]] && COMPREPLY+=("bash")
        [[ zsh == "$cur"* ]] && COMPREPLY+=("zsh")
    fi
}
complete -F _tkctx_completion tkctx
`

const zshCompletion = `#compdef tkctx

_tkctx() {
    local -a candidates

    if (( CURRENT == 2 )); then
        candidates=("${(@f)$(command tkctx __complete "$PREFIX")}")
        compadd -- "${candidates[@]}"
        if [[ completion == "$PREFIX"* ]]; then
            compadd -- completion
        fi
    elif (( CURRENT == 3 )) && [[ "${words[2]}" == completion ]]; then
        compadd -- bash zsh
    fi
}
compdef _tkctx tkctx
`

type configKind int

const (
	kubernetesConfig configKind = iota
	talosConfig
)

type clientConfig struct {
	path     string
	kind     configKind
	exists   bool
	mode     fs.FileMode
	root     yaml.Node
	contexts map[string][]string
	dirty    bool
}

type contextSummary struct {
	Name       string `yaml:"name"`
	Kubernetes bool   `yaml:"kubernetes"`
	Talos      bool   `yaml:"talos"`
}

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
		if err := encoder.Encode(groupContexts(contexts)); err != nil {
			return fmt.Errorf("write context list: %w", err)
		}

		return encoder.Close()

	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help"):
		_, err := io.WriteString(stdout, helpText)
		return err

	case len(args) >= 1 && args[0] == "__complete":
		if len(args) > 2 {
			return errors.New("internal completion accepts at most one prefix")
		}

		prefix := ""
		if len(args) == 2 {
			prefix = args[1]
		}

		contexts, err := discoverContexts(home)
		if err != nil {
			return err
		}
		for _, context := range contexts {
			if strings.HasPrefix(context.Name, prefix) {
				if _, err := fmt.Fprintln(stdout, context.Name); err != nil {
					return fmt.Errorf("write completion candidates: %w", err)
				}
			}
		}

		return nil

	case len(args) == 2 && args[0] == "completion":
		var completion string
		switch args[1] {
		case "bash":
			completion = bashCompletion
		case "zsh":
			completion = zshCompletion
		default:
			return fmt.Errorf("unsupported shell %q; supported shells: bash, zsh", args[1])
		}
		_, err := io.WriteString(stdout, completion)
		return err

	case len(args) >= 1 && args[0] == "completion":
		return errors.New("usage: tkctx completion <bash|zsh>")

	case len(args) == 1:
		if args[0] == "" {
			return errors.New("context name must not be empty")
		}
		if err := switchContext(home, args[0]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(stdout, "Switched to context %q.\n", clusterName(args[0]))
		return err

	default:
		return errors.New("usage: tkctx [<context> | completion <bash|zsh>]")
	}
}

func groupContexts(contexts []contextSummary) contextList {
	groups := contextGroups{
		Talos: make([]string, 0),
		Kube:  make([]string, 0),
	}
	for _, context := range contexts {
		if context.Talos {
			groups.Talos = append(groups.Talos, context.Name)
		}
		if context.Kubernetes {
			groups.Kube = append(groups.Kube, context.Name)
		}
	}
	return contextList{Contexts: groups}
}

func discoverContexts(home string) ([]contextSummary, error) {
	kubeConfigs, talosConfigs, err := loadConfigs(home)
	if err != nil {
		return nil, err
	}

	byName := make(map[string]contextSummary, contextCount(kubeConfigs)+contextCount(talosConfigs))
	for _, config := range kubeConfigs {
		for name := range config.contexts {
			context := byName[name]
			context.Name = name
			context.Kubernetes = true
			byName[name] = context
		}
	}
	for _, config := range talosConfigs {
		for name := range config.contexts {
			context := byName[name]
			context.Name = name
			context.Talos = true
			byName[name] = context
		}
	}

	contexts := make([]contextSummary, 0, len(byName))
	for _, context := range byName {
		contexts = append(contexts, context)
	}
	sort.Slice(contexts, func(i, j int) bool {
		return contexts[i].Name < contexts[j].Name
	})

	return contexts, nil
}

func switchContext(home, name string) error {
	requestedName := name
	name = clusterName(name)

	kubeConfigs, talosConfigs, err := loadConfigs(home)
	if err != nil {
		return err
	}

	kubeMatches := configsWithContext(kubeConfigs, name)
	talosMatches := configsWithContext(talosConfigs, name)
	if len(kubeMatches) == 0 && len(talosMatches) == 0 {
		return fmt.Errorf("context %q not found", requestedName)
	}

	pending := make([]*clientConfig, 0, 2)

	kubeDefaultPath := filepath.Join(home, ".kube", "config")
	if len(kubeMatches) > 0 {
		active, err := defaultClientConfig(kubeConfigs, kubeDefaultPath, kubernetesConfig)
		if err != nil {
			return fmt.Errorf("activate Kubernetes context %q: %w", requestedName, err)
		}

		source, err := preferredContextConfig(kubeMatches, active, name, requestedName)
		if err != nil {
			return fmt.Errorf("activate Kubernetes context %q: %w", requestedName, err)
		}
		actualName, err := active.importContext(source, name, requestedName)
		if err != nil {
			return fmt.Errorf("activate Kubernetes context %q: %w", requestedName, err)
		}
		active.setCurrent(actualName)
		pending = append(pending, active)
	} else if active := clientConfigAtPath(kubeConfigs, kubeDefaultPath); active != nil {
		active.unsetCurrent()
		pending = append(pending, active)
	}

	talosDefaultPath := filepath.Join(home, ".talos", "config")
	if len(talosMatches) > 0 {
		active, err := defaultClientConfig(talosConfigs, talosDefaultPath, talosConfig)
		if err != nil {
			return fmt.Errorf("activate Talos context %q: %w", requestedName, err)
		}

		source, err := preferredContextConfig(talosMatches, active, name, requestedName)
		if err != nil {
			return fmt.Errorf("activate Talos context %q: %w", requestedName, err)
		}
		actualName, err := active.importContext(source, name, requestedName)
		if err != nil {
			return fmt.Errorf("activate Talos context %q: %w", requestedName, err)
		}
		active.setCurrent(actualName)
		pending = append(pending, active)
	} else if active := clientConfigAtPath(talosConfigs, talosDefaultPath); active != nil {
		active.unsetCurrent()
		pending = append(pending, active)
	}

	return persistPendingConfigs(pending)
}

func persistPendingConfigs(pending []*clientConfig) error {
	encoded := make(map[*clientConfig][]byte, len(pending))
	for _, config := range pending {
		if !config.dirty {
			continue
		}
		data, err := config.encode()
		if err != nil {
			return err
		}
		encoded[config] = data
	}
	for _, config := range pending {
		data, ok := encoded[config]
		if !ok {
			continue
		}
		if err := atomicWriteFile(config.path, data, config.mode); err != nil {
			return fmt.Errorf("write %s: %w", config.path, err)
		}
	}
	return nil
}

func atomicWriteFile(path string, data []byte, mode fs.FileMode) error {
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		if info, lstatErr := os.Lstat(path); lstatErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to replace dangling symlink %s", path)
		} else if lstatErr != nil && !errors.Is(lstatErr, os.ErrNotExist) {
			return lstatErr
		}
		target = path
	} else if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".tmp-")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	removeTemporary := true
	defer func() {
		if removeTemporary {
			_ = os.Remove(temporaryName)
		}
	}()
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(mode.Perm()); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryName, target); err != nil {
		return err
	}
	removeTemporary = false
	return nil
}

func contextCount(configs []*clientConfig) int {
	count := 0
	for _, config := range configs {
		count += len(config.contexts)
	}
	return count
}

func configsWithContext(configs []*clientConfig, name string) []*clientConfig {
	matches := make([]*clientConfig, 0, 1)
	for _, config := range configs {
		if _, ok := config.contexts[name]; ok {
			matches = append(matches, config)
		}
	}
	return matches
}

func defaultClientConfig(configs []*clientConfig, path string, kind configKind) (*clientConfig, error) {
	path = filepath.Clean(path)
	if config := clientConfigAtPath(configs, path); config != nil {
		if len(config.root.Content) == 0 {
			config.root = newClientConfigRoot(kind)
		}
		return config, nil
	}

	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
				return nil, fmt.Errorf("default config %s is a dangling symlink", path)
			}
		}
		return nil, fmt.Errorf("default config %s exists but was not recognized", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect default config %s: %w", path, err)
	}

	return &clientConfig{
		path:     path,
		kind:     kind,
		exists:   true,
		mode:     0o600,
		root:     newClientConfigRoot(kind),
		contexts: make(map[string][]string),
	}, nil
}

func clientConfigAtPath(configs []*clientConfig, path string) *clientConfig {
	path = filepath.Clean(path)
	for _, config := range configs {
		if filepath.Clean(config.path) == path || sameFile(config.path, path) {
			return config
		}
	}
	return nil
}

func sameFile(first, second string) bool {
	firstInfo, firstErr := os.Stat(first)
	secondInfo, secondErr := os.Stat(second)
	return firstErr == nil && secondErr == nil && os.SameFile(firstInfo, secondInfo)
}

func newClientConfigRoot(kind configKind) yaml.Node {
	mapping := mappingNode()
	root := yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{mapping}}
	if kind == kubernetesConfig {
		mapping.Content = append(mapping.Content,
			stringNode("apiVersion"), stringNode("v1"),
			stringNode("kind"), stringNode("Config"),
			stringNode("clusters"), sequenceNode(),
			stringNode("users"), sequenceNode(),
			stringNode("contexts"), sequenceNode(),
		)
	} else {
		mapping.Content = append(mapping.Content, stringNode("contexts"), mappingNode())
	}
	return root
}

func preferredContextConfig(matches []*clientConfig, active *clientConfig, canonical, requested string) (*clientConfig, error) {
	nested := make([]*clientConfig, 0, len(matches))
	exactNested := make([]*clientConfig, 0, 1)
	activeHasExact := false

	for _, config := range matches {
		hasExact := containsString(config.contexts[canonical], requested)
		if config == active {
			activeHasExact = hasExact
			continue
		}
		nested = append(nested, config)
		if hasExact {
			exactNested = append(exactNested, config)
		}
	}

	if requested != canonical && active.kind == kubernetesConfig {
		switch len(exactNested) {
		case 1:
			return exactNested[0], nil
		case 0:
			if activeHasExact {
				return active, nil
			}
			return nil, fmt.Errorf("qualified Kubernetes context %q not found", requested)
		default:
			return nil, ambiguousContextError(requested, exactNested)
		}
	}

	switch len(nested) {
	case 0:
		return active, nil
	case 1:
		return nested[0], nil
	default:
		return nil, ambiguousContextError(canonical, nested)
	}
}

func ambiguousContextError(name string, configs []*clientConfig) error {
	paths := make([]string, 0, len(configs))
	for _, config := range configs {
		paths = append(paths, config.path)
	}
	sort.Strings(paths)
	return fmt.Errorf("context %q is defined in multiple config files: %s", name, strings.Join(paths, ", "))
}

func loadConfigs(home string) ([]*clientConfig, []*clientConfig, error) {
	kubeConfigs, err := findConfigs(filepath.Join(home, ".kube"), kubernetesConfig)
	if err != nil {
		return nil, nil, err
	}

	talosConfigs, err := findConfigs(filepath.Join(home, ".talos"), talosConfig)
	if err != nil {
		return nil, nil, err
	}

	return kubeConfigs, talosConfigs, nil
}

func findConfigs(root string, kind configKind) ([]*clientConfig, error) {
	info, err := os.Stat(root)
	if errors.Is(err, os.ErrNotExist) {
		return []*clientConfig{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}

	scanRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", root, err)
	}

	configs := make([]*clientConfig, 0, 1)
	seen := make(map[string]struct{})
	err = filepath.WalkDir(scanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if kind == kubernetesConfig {
				relative, err := filepath.Rel(scanRoot, path)
				if err != nil {
					return err
				}
				if relative == "cache" || relative == "http-cache" {
					return fs.SkipDir
				}
			}
			return nil
		}

		fileInfo, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !fileInfo.Mode().IsRegular() {
			return nil
		}

		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		if _, duplicate := seen[resolved]; duplicate {
			return nil
		}

		relative, err := filepath.Rel(scanRoot, path)
		if err != nil {
			return err
		}
		logicalPath := filepath.Join(root, relative)
		config, recognized, err := loadConfig(logicalPath, kind, likelyConfigFile(logicalPath))
		if err != nil {
			return err
		}
		if recognized {
			seen[resolved] = struct{}{}
			configs = append(configs, config)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan %s: %w", root, err)
	}

	return configs, nil
}

func likelyConfigFile(path string) bool {
	switch strings.ToLower(filepath.Base(path)) {
	case "config", "kubeconfig", "talosconfig":
		return true
	default:
		return false
	}
}

func loadConfig(path string, kind configKind, strict bool) (*clientConfig, bool, error) {
	config := &clientConfig{
		path:     path,
		kind:     kind,
		exists:   true,
		contexts: make(map[string][]string),
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, false, fmt.Errorf("stat %s: %w", path, err)
	}
	config.mode = info.Mode()
	if len(bytes.TrimSpace(data)) == 0 {
		return config, strict, nil
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&config.root); err != nil {
		if strict {
			return nil, false, fmt.Errorf("parse %s: %w", path, err)
		}
		return nil, false, nil
	}

	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if strict {
			if err != nil {
				return nil, false, fmt.Errorf("parse %s: %w", path, err)
			}
			return nil, false, fmt.Errorf("parse %s: multiple YAML documents are not supported", path)
		}
		return nil, false, nil
	}

	mapping, err := rootMapping(&config.root)
	if err != nil {
		if strict {
			return nil, false, fmt.Errorf("parse %s: %w", path, err)
		}
		return nil, false, nil
	}

	contextsNode := mappingValue(mapping, "contexts")
	if contextsNode == nil {
		return config, strict || looksLikeClientConfig(mapping, kind), nil
	}
	if isNull(contextsNode) {
		return config, true, nil
	}

	node := dereference(contextsNode)
	expectedKind := kind == kubernetesConfig && node.Kind == yaml.SequenceNode ||
		kind == talosConfig && node.Kind == yaml.MappingNode
	if !expectedKind && !strict && !looksLikeClientConfig(mapping, kind) {
		return nil, false, nil
	}

	switch kind {
	case kubernetesConfig:
		err = loadKubernetesContexts(config.contexts, contextsNode)
	case talosConfig:
		err = loadTalosContexts(config.contexts, contextsNode)
	default:
		err = errors.New("unknown config kind")
	}
	if err != nil {
		return nil, false, fmt.Errorf("parse %s: %w", path, err)
	}

	return config, true, nil
}

func looksLikeClientConfig(mapping *yaml.Node, kind configKind) bool {
	if kind == talosConfig {
		return mappingValue(mapping, "context") != nil
	}

	kindNode := dereference(mappingValue(mapping, "kind"))
	return kindNode != nil && kindNode.Kind == yaml.ScalarNode && kindNode.Value == "Config"
}

func loadKubernetesContexts(contexts map[string][]string, node *yaml.Node) error {
	node = dereference(node)
	if node.Kind != yaml.SequenceNode {
		return errors.New("contexts must be a sequence")
	}

	for _, item := range node.Content {
		item = dereference(item)
		if item.Kind != yaml.MappingNode {
			return errors.New("each Kubernetes context must be a mapping")
		}

		nameNode := dereference(mappingValue(item, "name"))
		if nameNode == nil || nameNode.Kind != yaml.ScalarNode || nameNode.Value == "" {
			return errors.New("each Kubernetes context must have a non-empty name")
		}
		if err := addContext(contexts, clusterName(nameNode.Value), nameNode.Value); err != nil {
			return fmt.Errorf("duplicate Kubernetes context %q", nameNode.Value)
		}
	}

	return nil
}

func loadTalosContexts(contexts map[string][]string, node *yaml.Node) error {
	node = dereference(node)
	if node.Kind != yaml.MappingNode {
		return errors.New("contexts must be a mapping")
	}

	for index := 0; index < len(node.Content); index += 2 {
		nameNode := dereference(node.Content[index])
		if nameNode.Kind != yaml.ScalarNode || nameNode.Value == "" {
			return errors.New("each Talos context must have a non-empty name")
		}
		if err := addContext(contexts, nameNode.Value, nameNode.Value); err != nil {
			return fmt.Errorf("duplicate Talos context %q", nameNode.Value)
		}
	}

	return nil
}

func clusterName(name string) string {
	separator := strings.LastIndexByte(name, '@')
	if separator >= 0 && separator+1 < len(name) {
		return name[separator+1:]
	}
	return name
}

func addContext(contexts map[string][]string, canonical, actual string) error {
	for _, existing := range contexts[canonical] {
		if existing == actual {
			return errors.New("duplicate context")
		}
	}
	contexts[canonical] = append(contexts[canonical], actual)
	return nil
}

func (config *clientConfig) contextName(canonical, requested string) string {
	candidates := config.contexts[canonical]
	for _, candidate := range candidates {
		if candidate == requested {
			return candidate
		}
	}

	mapping, err := rootMapping(&config.root)
	if err == nil {
		currentNode := dereference(mappingValue(mapping, config.currentKey()))
		if currentNode != nil && currentNode.Kind == yaml.ScalarNode {
			for _, candidate := range candidates {
				if candidate == currentNode.Value {
					return candidate
				}
			}
		}
	}

	for _, candidate := range candidates {
		if candidate == canonical {
			return candidate
		}
	}
	return candidates[0]
}

func (config *clientConfig) importContext(source *clientConfig, canonical, requested string) (string, error) {
	actual := source.contextName(canonical, requested)
	if config == source {
		return actual, nil
	}
	if config.kind != source.kind {
		return "", errors.New("cannot import a context from another config kind")
	}

	var changed bool
	var err error
	switch config.kind {
	case kubernetesConfig:
		changed, err = importKubernetesContext(config, source, actual)
	case talosConfig:
		changed, err = importTalosContext(config, source, actual)
	default:
		err = errors.New("unknown config kind")
	}
	if err != nil {
		return "", err
	}

	if !containsString(config.contexts[canonical], actual) {
		config.contexts[canonical] = append(config.contexts[canonical], actual)
	}
	config.dirty = changed || config.dirty
	return actual, nil
}

func importKubernetesContext(destinationConfig, sourceConfig *clientConfig, name string) (bool, error) {
	destination, err := rootMapping(&destinationConfig.root)
	if err != nil {
		return false, err
	}
	source, err := rootMapping(&sourceConfig.root)
	if err != nil {
		return false, err
	}

	sourceContext, err := namedSequenceItem(source, "contexts", name)
	if err != nil {
		return false, err
	}
	if sourceContext == nil {
		return false, fmt.Errorf("Kubernetes context %q has no definition", name)
	}
	contextNode, err := materializeYAMLNode(sourceContext)
	if err != nil {
		return false, fmt.Errorf("materialize Kubernetes context %q: %w", name, err)
	}
	contextMapping := dereference(mappingValue(contextNode, "context"))
	if contextMapping == nil || contextMapping.Kind != yaml.MappingNode {
		return false, fmt.Errorf("Kubernetes context %q has no context mapping", name)
	}

	changed := false
	for _, reference := range []struct {
		collection string
		key        string
	}{
		{collection: "clusters", key: "cluster"},
		{collection: "users", key: "user"},
	} {
		referenceNode := dereference(mappingValue(contextMapping, reference.key))
		if referenceNode == nil || referenceNode.Kind != yaml.ScalarNode || referenceNode.Value == "" {
			continue
		}

		originalName := referenceNode.Value
		definition, err := namedSequenceItem(source, reference.collection, originalName)
		if err != nil {
			return false, err
		}
		if definition == nil {
			return false, fmt.Errorf("Kubernetes context %q references missing %s entry %q", name, reference.collection, originalName)
		}

		definition, err = materializeYAMLNode(definition)
		if err != nil {
			return false, fmt.Errorf("materialize Kubernetes %s entry %q: %w", reference.collection, originalName, err)
		}
		rebaseKubernetesPaths(definition, reference.collection, sourceConfig.path)

		importedName, imported, err := importKubernetesDependency(destination, reference.collection, originalName, name, definition)
		if err != nil {
			return false, err
		}
		if importedName != originalName {
			setMappingString(contextMapping, reference.key, importedName)
		}
		changed = imported || changed
	}

	contextChanged, err := upsertNamedSequenceItem(destination, "contexts", name, contextNode)
	if err != nil {
		return false, err
	}
	return contextChanged || changed, nil
}

func importKubernetesDependency(destination *yaml.Node, collection, name, contextName string, definition *yaml.Node) (string, bool, error) {
	existing, err := namedSequenceItem(destination, collection, name)
	if err != nil {
		return "", false, err
	}
	if existing == nil {
		changed, err := upsertNamedSequenceItem(destination, collection, name, definition)
		return name, changed, err
	}
	if yamlNodesEqual(existing, definition) {
		return name, false, nil
	}

	base := name + "@" + clusterName(contextName)
	for suffix := 1; ; suffix++ {
		candidate := base
		if suffix > 1 {
			candidate = fmt.Sprintf("%s-%d", base, suffix)
		}

		renamed, err := materializeYAMLNode(definition)
		if err != nil {
			return "", false, err
		}
		setMappingString(renamed, "name", candidate)

		existingCandidate, err := namedSequenceItem(destination, collection, candidate)
		if err != nil {
			return "", false, err
		}
		if existingCandidate == nil {
			changed, err := upsertNamedSequenceItem(destination, collection, candidate, renamed)
			return candidate, changed, err
		}
		if yamlNodesEqual(existingCandidate, renamed) {
			return candidate, false, nil
		}
	}
}

func rebaseKubernetesPaths(definition *yaml.Node, collection, sourcePath string) {
	bodyKey := "cluster"
	pathKeys := []string{"certificate-authority"}
	if collection == "users" {
		bodyKey = "user"
		pathKeys = []string{"client-certificate", "client-key", "tokenFile"}
	}

	body := dereference(mappingValue(definition, bodyKey))
	if body == nil || body.Kind != yaml.MappingNode {
		return
	}
	for _, key := range pathKeys {
		value := dereference(mappingValue(body, key))
		if value == nil || value.Kind != yaml.ScalarNode || value.Value == "" || filepath.IsAbs(value.Value) {
			continue
		}
		setMappingString(body, key, filepath.Clean(filepath.Join(filepath.Dir(sourcePath), value.Value)))
	}
}

func importTalosContext(destinationConfig, sourceConfig *clientConfig, name string) (bool, error) {
	destination, err := rootMapping(&destinationConfig.root)
	if err != nil {
		return false, err
	}
	source, err := rootMapping(&sourceConfig.root)
	if err != nil {
		return false, err
	}

	sourceContexts, err := mappingCollection(source, "contexts", false)
	if err != nil {
		return false, err
	}
	if sourceContexts == nil {
		return false, fmt.Errorf("Talos context %q has no definition", name)
	}

	keyNode, valueNode := mappingEntry(sourceContexts, name)
	if valueNode == nil {
		return false, fmt.Errorf("Talos context %q has no definition", name)
	}
	keyNode, err = materializeYAMLNode(keyNode)
	if err != nil {
		return false, err
	}
	valueNode, err = materializeYAMLNode(valueNode)
	if err != nil {
		return false, err
	}

	destinationContexts, err := mappingCollection(destination, "contexts", true)
	if err != nil {
		return false, err
	}
	return upsertMappingEntry(destinationContexts, keyNode, valueNode), nil
}

func namedSequenceItem(mapping *yaml.Node, collection, name string) (*yaml.Node, error) {
	sequence, err := sequenceCollection(mapping, collection, false)
	if err != nil || sequence == nil {
		return nil, err
	}

	for _, item := range sequence.Content {
		item = dereference(item)
		if item == nil || item.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("%s entries must be mappings", collection)
		}
		nameNode := dereference(mappingValue(item, "name"))
		if nameNode != nil && nameNode.Kind == yaml.ScalarNode && nameNode.Value == name {
			return item, nil
		}
	}
	return nil, nil
}

func upsertNamedSequenceItem(mapping *yaml.Node, collection, name string, source *yaml.Node) (bool, error) {
	sequence, err := sequenceCollection(mapping, collection, true)
	if err != nil {
		return false, err
	}

	for index, item := range sequence.Content {
		item = dereference(item)
		if item == nil || item.Kind != yaml.MappingNode {
			return false, fmt.Errorf("%s entries must be mappings", collection)
		}
		nameNode := dereference(mappingValue(item, "name"))
		if nameNode != nil && nameNode.Kind == yaml.ScalarNode && nameNode.Value == name {
			if yamlNodesEqual(item, source) {
				return false, nil
			}
			sequence.Content[index] = source
			return true, nil
		}
	}

	sequence.Content = append(sequence.Content, source)
	return true, nil
}

func sequenceCollection(mapping *yaml.Node, key string, create bool) (*yaml.Node, error) {
	index := mappingValueIndex(mapping, key)
	if index < 0 {
		if !create {
			return nil, nil
		}
		node := sequenceNode()
		mapping.Content = append(mapping.Content, stringNode(key), node)
		return node, nil
	}

	raw := mapping.Content[index+1]
	if isNull(raw) && create {
		node := sequenceNode()
		mapping.Content[index+1] = node
		return node, nil
	}

	node := dereference(raw)
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s must be a sequence", key)
	}
	return node, nil
}

func mappingCollection(mapping *yaml.Node, key string, create bool) (*yaml.Node, error) {
	index := mappingValueIndex(mapping, key)
	if index < 0 {
		if !create {
			return nil, nil
		}
		node := mappingNode()
		mapping.Content = append(mapping.Content, stringNode(key), node)
		return node, nil
	}

	raw := mapping.Content[index+1]
	if isNull(raw) && create {
		node := mappingNode()
		mapping.Content[index+1] = node
		return node, nil
	}

	node := dereference(raw)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s must be a mapping", key)
	}
	return node, nil
}

func mappingEntry(mapping *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		keyNode := dereference(mapping.Content[index])
		if keyNode != nil && keyNode.Kind == yaml.ScalarNode && keyNode.Value == key {
			return mapping.Content[index], mapping.Content[index+1]
		}
	}
	return nil, nil
}

func upsertMappingEntry(mapping, keyNode, valueNode *yaml.Node) bool {
	key := dereference(keyNode)
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		existingKey := dereference(mapping.Content[index])
		if existingKey != nil && existingKey.Kind == yaml.ScalarNode && existingKey.Value == key.Value {
			if yamlNodesEqual(existingKey, keyNode) && yamlNodesEqual(mapping.Content[index+1], valueNode) {
				return false
			}
			mapping.Content[index] = keyNode
			mapping.Content[index+1] = valueNode
			return true
		}
	}
	mapping.Content = append(mapping.Content, keyNode, valueNode)
	return true
}

func materializeYAMLNode(node *yaml.Node) (*yaml.Node, error) {
	return materializeYAMLNodeGraph(node, make(map[*yaml.Node]bool))
}

func materializeYAMLNodeGraph(node *yaml.Node, visiting map[*yaml.Node]bool) (*yaml.Node, error) {
	original := node
	node = dereference(node)
	if node == nil {
		if original != nil {
			return nil, errors.New("invalid or cyclic YAML alias")
		}
		return nil, nil
	}
	if visiting[node] {
		return nil, errors.New("cyclic YAML aliases are not supported")
	}
	visiting[node] = true
	defer delete(visiting, node)

	clone := *node
	clone.Anchor = ""
	clone.Alias = nil
	clone.Content = make([]*yaml.Node, len(node.Content))
	for index, child := range node.Content {
		materialized, err := materializeYAMLNodeGraph(child, visiting)
		if err != nil {
			return nil, err
		}
		clone.Content[index] = materialized
	}
	if clone.Kind == yaml.MappingNode {
		if err := expandYAMLMerge(&clone); err != nil {
			return nil, err
		}
	}
	return &clone, nil
}

func expandYAMLMerge(mapping *yaml.Node) error {
	content := make([]*yaml.Node, 0, len(mapping.Content))
	merged := make([]*yaml.Node, 0, 1)
	keys := make(map[string]struct{})

	for index := 0; index+1 < len(mapping.Content); index += 2 {
		key := dereference(mapping.Content[index])
		if key != nil && key.Kind == yaml.ScalarNode && (key.Tag == "!!merge" || key.Value == "<<") {
			value := dereference(mapping.Content[index+1])
			switch {
			case value == nil:
				return errors.New("YAML merge value is empty")
			case value.Kind == yaml.MappingNode:
				merged = append(merged, value)
			case value.Kind == yaml.SequenceNode:
				for _, item := range value.Content {
					item = dereference(item)
					if item == nil || item.Kind != yaml.MappingNode {
						return errors.New("YAML merge sequence entries must be mappings")
					}
					merged = append(merged, item)
				}
			default:
				return errors.New("YAML merge value must be a mapping or sequence")
			}
			continue
		}

		content = append(content, mapping.Content[index], mapping.Content[index+1])
		if key != nil && key.Kind == yaml.ScalarNode {
			keys[key.Value] = struct{}{}
		}
	}

	for _, source := range merged {
		for index := 0; index+1 < len(source.Content); index += 2 {
			key := dereference(source.Content[index])
			if key == nil || key.Kind != yaml.ScalarNode {
				continue
			}
			if _, exists := keys[key.Value]; exists {
				continue
			}
			keys[key.Value] = struct{}{}
			content = append(content, source.Content[index], source.Content[index+1])
		}
	}

	mapping.Content = content
	return nil
}

func yamlNodesEqual(first, second *yaml.Node) bool {
	var firstValue interface{}
	if first == nil || first.Decode(&firstValue) != nil {
		return false
	}
	var secondValue interface{}
	if second == nil || second.Decode(&secondValue) != nil {
		return false
	}
	return reflect.DeepEqual(firstValue, secondValue)
}

func stringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func sequenceNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
}

func mappingNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (config *clientConfig) setCurrent(name string) {
	if !config.exists {
		return
	}

	mapping, err := rootMapping(&config.root)
	if err != nil {
		return
	}
	config.dirty = setMappingString(mapping, config.currentKey(), name) || config.dirty
}

func (config *clientConfig) unsetCurrent() {
	if !config.exists || len(config.root.Content) == 0 {
		return
	}

	mapping, err := rootMapping(&config.root)
	if err != nil {
		return
	}
	config.dirty = removeMappingValue(mapping, config.currentKey()) || config.dirty
}

func (config *clientConfig) currentKey() string {
	if config.kind == kubernetesConfig {
		return "current-context"
	}
	return "context"
}

func (config *clientConfig) encode() ([]byte, error) {
	var buffer bytes.Buffer
	encoder := yaml.NewEncoder(&buffer)
	encoder.SetIndent(2)
	if err := encoder.Encode(&config.root); err != nil {
		return nil, fmt.Errorf("encode %s: %w", config.path, err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("encode %s: %w", config.path, err)
	}

	data := buffer.Bytes()
	var validated yaml.Node
	if err := yaml.Unmarshal(data, &validated); err != nil {
		return nil, fmt.Errorf("validate encoded %s: %w", config.path, err)
	}
	return data, nil
}

func rootMapping(root *yaml.Node) (*yaml.Node, error) {
	node := dereference(root)
	if node == nil {
		return nil, errors.New("empty YAML document")
	}
	if node.Kind == yaml.DocumentNode {
		if len(node.Content) != 1 {
			return nil, errors.New("YAML document must contain one root value")
		}
		node = dereference(node.Content[0])
	}
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, errors.New("root value must be a mapping")
	}
	return node, nil
}

func mappingValue(mapping *yaml.Node, key string) *yaml.Node {
	index := mappingValueIndex(mapping, key)
	if index < 0 {
		return nil
	}
	return mapping.Content[index+1]
}

func mappingValueIndex(mapping *yaml.Node, key string) int {
	mapping = dereference(mapping)
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return -1
	}

	for index := 0; index+1 < len(mapping.Content); index += 2 {
		keyNode := dereference(mapping.Content[index])
		if keyNode != nil && keyNode.Kind == yaml.ScalarNode && keyNode.Value == key {
			return index
		}
	}
	return -1
}

func setMappingString(mapping *yaml.Node, key, value string) bool {
	index := mappingValueIndex(mapping, key)
	if index >= 0 {
		valueNode := dereference(mapping.Content[index+1])
		if valueNode != nil && valueNode.Kind == yaml.ScalarNode && valueNode.Tag == "!!str" && valueNode.Value == value {
			return false
		}
		mapping.Content[index+1] = stringNode(value)
		return true
	}

	mapping.Content = append(mapping.Content, stringNode(key), stringNode(value))
	return true
}

func removeMappingValue(mapping *yaml.Node, key string) bool {
	index := mappingValueIndex(mapping, key)
	if index < 0 {
		return false
	}
	mapping.Content = append(mapping.Content[:index], mapping.Content[index+2:]...)
	return true
}

func dereference(node *yaml.Node) *yaml.Node {
	seen := make(map[*yaml.Node]struct{})
	for node != nil && node.Kind == yaml.AliasNode {
		if _, exists := seen[node]; exists {
			return nil
		}
		seen[node] = struct{}{}
		node = node.Alias
	}
	return node
}

func isNull(node *yaml.Node) bool {
	node = dereference(node)
	return node != nil && node.Kind == yaml.ScalarNode && node.Tag == "!!null"
}
