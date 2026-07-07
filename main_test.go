package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const kubeFixture = `apiVersion: v1
kind: Config
current-context: shared
clusters: []
users: []
contexts:
  - name: shared
    context:
      cluster: shared
      user: admin
  - name: kube-only
    context:
      cluster: kube-only
      user: admin
`

const talosFixture = `context: talos-only
contexts:
  shared:
    endpoints:
      - 10.0.0.1
    ca: keep-me
  talos-only:
    endpoints:
      - 10.0.0.2
`

const nestedKubeFixture = `apiVersion: v1
kind: Config
current-context: nested-kube
clusters:
  - name: nested-shared
    cluster:
      server: https://10.0.1.1:6443
  - name: nested-kube
    cluster:
      server: https://10.0.1.2:6443
contexts:
  - name: nested-shared
    context:
      cluster: nested-shared
  - name: nested-kube
    context:
      cluster: nested-kube
`

const nestedTalosFixture = `context: nested-talos
contexts:
  nested-shared:
    endpoints:
      - 10.0.1.1
  nested-talos:
    endpoints:
      - 10.0.1.2
`

func TestListContexts(t *testing.T) {
	home := fixtureHome(t)

	output, err := runCommand(home)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}

	var got contextList
	if err := yaml.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("output is not YAML: %v\n%s", err, output)
	}

	want := contextList{Contexts: contextGroups{
		Talos: []string{"nested-shared", "nested-talos", "shared", "talos-only"},
		Kube:  []string{"kube-only", "nested-kube", "nested-shared", "shared"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("context list = %#v, want %#v", got, want)
	}
}

func TestUserQualifiedKubernetesContextMatchesTalos(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".kube", "clusters", "stable", "kubeconfig.yaml"), `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://10.0.2.1:6443
users:
  - name: admin
    user:
      token: keep-me
contexts:
  - name: admin@stable
    context:
      cluster: stable
      user: admin
current-context: old
`, 0o600)
	writeFile(t, filepath.Join(home, ".talos", "clusters", "stable", "talosconfig"), `contexts:
  stable:
    endpoints:
      - 10.0.2.1
context: old
`, 0o600)

	output, err := runCommand(home)
	if err != nil {
		t.Fatalf("list contexts error = %v", err)
	}
	var got contextList
	if err := yaml.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("output is not YAML: %v", err)
	}
	want := contextList{Contexts: contextGroups{
		Talos: []string{"stable"},
		Kube:  []string{"stable"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("context list = %#v, want %#v", got, want)
	}

	switchOutput, err := runCommand(home, "stable")
	if err != nil {
		t.Fatalf("switch by cluster name error = %v", err)
	}
	if switchOutput != "Switched to context \"stable\".\n" {
		t.Fatalf("switch output = %q", switchOutput)
	}

	kubeSource := filepath.Join(home, ".kube", "clusters", "stable", "kubeconfig.yaml")
	talosSource := filepath.Join(home, ".talos", "clusters", "stable", "talosconfig")
	kubeDefault := filepath.Join(home, ".kube", "config")
	talosDefault := filepath.Join(home, ".talos", "config")
	assertTopLevelString(t, kubeSource, "current-context", stringPointer("old"))
	assertTopLevelString(t, talosSource, "context", stringPointer("old"))
	assertTopLevelString(t, kubeDefault, "current-context", stringPointer("admin@stable"))
	assertTopLevelString(t, talosDefault, "context", stringPointer("stable"))
	assertKubernetesNamedEntry(t, kubeDefault, "contexts", "admin@stable")
	assertKubernetesNamedEntry(t, kubeDefault, "clusters", "stable")
	assertKubernetesNamedEntry(t, kubeDefault, "users", "admin")
	assertTalosContext(t, talosDefault, "stable")
	assertMode(t, kubeDefault, 0o600)
	assertMode(t, talosDefault, 0o600)

	if _, err := runCommand(home, "admin@stable"); err != nil {
		t.Fatalf("switch by qualified context name error = %v", err)
	}

	candidates, err := runCommand(home, "__complete", "sta")
	if err != nil {
		t.Fatalf("completion error = %v", err)
	}
	if candidates != "stable\n" {
		t.Fatalf("completion candidates = %q, want %q", candidates, "stable\n")
	}
}

func TestNestedKubernetesImportPreservesConflictingDependencies(t *testing.T) {
	home := t.TempDir()
	kubeDefault := filepath.Join(home, ".kube", "config")
	writeFile(t, kubeDefault, `apiVersion: v1
kind: Config
current-context: existing
clusters:
  - name: shared
    cluster:
      server: https://old.example.test
users:
  - name: admin
    user:
      token: old-token
contexts:
  - name: existing
    context:
      cluster: shared
      user: admin
`, 0o600)
	writeFile(t, filepath.Join(home, ".kube", "configs", "stable"), `apiVersion: v1
kind: Config
clusters:
  - name: shared
    cluster:
      server: https://new.example.test
users:
  - name: admin
    user:
      token: new-token
contexts:
  - name: admin@stable
    context:
      cluster: shared
      user: admin
`, 0o600)

	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	assertTopLevelString(t, kubeDefault, "current-context", stringPointer("admin@stable"))
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "clusters", "shared"), "https://old.example.test", "cluster", "server")
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "users", "admin"), "old-token", "user", "token")
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "contexts", "existing"), "shared", "context", "cluster")
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "contexts", "existing"), "admin", "context", "user")

	selected := kubernetesNamedEntry(t, kubeDefault, "contexts", "admin@stable")
	assertNestedString(t, selected, "shared@stable", "context", "cluster")
	assertNestedString(t, selected, "admin@stable", "context", "user")
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "clusters", "shared@stable"), "https://new.example.test", "cluster", "server")
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "users", "admin@stable"), "new-token", "user", "token")
}

func TestNestedKubernetesImportRebasesRelativePaths(t *testing.T) {
	home := t.TempDir()
	sourcePath := filepath.Join(home, ".kube", "configs", "stable", "kubeconfig")
	writeFile(t, sourcePath, `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://stable.example.test
      certificate-authority: certs/ca.crt
users:
  - name: admin
    user:
      client-certificate: certs/client.crt
      client-key: certs/client.key
      tokenFile: tokens/admin
contexts:
  - name: admin@stable
    context:
      cluster: stable
      user: admin
`, 0o600)

	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	kubeDefault := filepath.Join(home, ".kube", "config")
	cluster := kubernetesNamedEntry(t, kubeDefault, "clusters", "stable")
	user := kubernetesNamedEntry(t, kubeDefault, "users", "admin")
	assertNestedString(t, cluster, filepath.Join(filepath.Dir(sourcePath), "certs", "ca.crt"), "cluster", "certificate-authority")
	assertNestedString(t, user, filepath.Join(filepath.Dir(sourcePath), "certs", "client.crt"), "user", "client-certificate")
	assertNestedString(t, user, filepath.Join(filepath.Dir(sourcePath), "certs", "client.key"), "user", "client-key")
	assertNestedString(t, user, filepath.Join(filepath.Dir(sourcePath), "tokens", "admin"), "user", "tokenFile")
}

func TestSwitchWithSymlinkedConfigDirectories(t *testing.T) {
	home := t.TempDir()
	kubeStorage := filepath.Join(home, "storage", "kube")
	talosStorage := filepath.Join(home, "storage", "talos")
	writeFile(t, filepath.Join(kubeStorage, "config"), `apiVersion: v1
kind: Config
custom: keep-kube
current-context: existing
clusters:
  - name: existing
    cluster:
      server: https://existing.example.test
contexts:
  - name: existing
    context:
      cluster: existing
`, 0o600)
	writeFile(t, filepath.Join(kubeStorage, "configs", "stable"), `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://stable.example.test
contexts:
  - name: admin@stable
    context:
      cluster: stable
`, 0o600)
	writeFile(t, filepath.Join(talosStorage, "config"), `custom: keep-talos
context: existing
contexts:
  existing:
    endpoints:
      - 10.0.0.1
`, 0o600)
	writeFile(t, filepath.Join(talosStorage, "configs", "stable"), `contexts:
  stable:
    endpoints:
      - 10.0.0.2
`, 0o600)

	if err := os.Symlink(kubeStorage, filepath.Join(home, ".kube")); err != nil {
		t.Skipf("create .kube symlink: %v", err)
	}
	if err := os.Symlink(talosStorage, filepath.Join(home, ".talos")); err != nil {
		t.Skipf("create .talos symlink: %v", err)
	}

	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	kubeDefault := filepath.Join(home, ".kube", "config")
	talosDefault := filepath.Join(home, ".talos", "config")
	assertTopLevelString(t, kubeDefault, "current-context", stringPointer("admin@stable"))
	assertTopLevelString(t, talosDefault, "context", stringPointer("stable"))
	if got := readMapping(t, kubeDefault)["custom"]; got != "keep-kube" {
		t.Fatalf("Kubernetes custom field = %#v, want keep-kube", got)
	}
	if got := readMapping(t, talosDefault)["custom"]; got != "keep-talos" {
		t.Fatalf("Talos custom field = %#v, want keep-talos", got)
	}
	assertKubernetesNamedEntry(t, kubeDefault, "contexts", "existing")
	assertKubernetesNamedEntry(t, kubeDefault, "contexts", "admin@stable")
	assertTalosContext(t, talosDefault, "existing")
	assertTalosContext(t, talosDefault, "stable")
}

func TestSwitchInitializesEmptyDefaultConfigs(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".kube", "config"), "", 0o600)
	writeFile(t, filepath.Join(home, ".kube", "configs", "stable"), `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://stable.example.test
contexts:
  - name: admin@stable
    context:
      cluster: stable
`, 0o600)
	writeFile(t, filepath.Join(home, ".talos", "config"), "\n", 0o600)
	writeFile(t, filepath.Join(home, ".talos", "configs", "stable"), `contexts:
  stable:
    endpoints:
      - 10.0.0.1
`, 0o600)

	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	kubeDefault := filepath.Join(home, ".kube", "config")
	talosDefault := filepath.Join(home, ".talos", "config")
	assertTopLevelString(t, kubeDefault, "current-context", stringPointer("admin@stable"))
	assertTopLevelString(t, talosDefault, "context", stringPointer("stable"))
	assertKubernetesNamedEntry(t, kubeDefault, "clusters", "stable")
	assertTalosContext(t, talosDefault, "stable")
}

func TestSwitchRefusesToReplaceDanglingDefaultSymlink(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".kube", "configs", "stable"), `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://stable.example.test
contexts:
  - name: admin@stable
    context:
      cluster: stable
`, 0o600)

	defaultPath := filepath.Join(home, ".kube", "config")
	targetPath := filepath.Join(home, ".kube", "missing-config")
	if err := os.Symlink(targetPath, defaultPath); err != nil {
		t.Skipf("create dangling config symlink: %v", err)
	}

	_, err := runCommand(home, "stable")
	if err == nil || !strings.Contains(err.Error(), "is a dangling symlink") {
		t.Fatalf("run() error = %v, want dangling symlink error", err)
	}
	info, err := os.Lstat(defaultPath)
	if err != nil {
		t.Fatalf("lstat default symlink: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("default path mode = %v, want symlink", info.Mode())
	}
	if _, err := os.Stat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dangling target unexpectedly created: %v", err)
	}
}

func TestSwitchMaterializesAliasesAndDoesNotMutateSharedScalar(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".kube", "config"), `apiVersion: v1
kind: Config
selected: &selected old
current-context: *selected
copy: *selected
contexts: []
clusters: []
users: []
`, 0o600)
	writeFile(t, filepath.Join(home, ".kube", "configs", "stable"), `apiVersion: v1
kind: Config
shared-cluster: &shared-cluster
  server: https://stable.example.test
shared-context: &shared-context
  cluster: stable
clusters:
  - name: stable
    cluster: *shared-cluster
contexts:
  - name: admin@stable
    context:
      <<: *shared-context
`, 0o600)
	writeFile(t, filepath.Join(home, ".talos", "configs", "stable"), `shared-context: &shared-context
  endpoints:
    - 10.0.0.1
contexts:
  stable: *shared-context
`, 0o600)

	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	kubeDefault := filepath.Join(home, ".kube", "config")
	talosDefault := filepath.Join(home, ".talos", "config")
	assertTopLevelString(t, kubeDefault, "current-context", stringPointer("admin@stable"))
	if got := readMapping(t, kubeDefault)["copy"]; got != "old" {
		t.Fatalf("shared alias target changed: copy = %#v, want old", got)
	}
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "clusters", "stable"), "https://stable.example.test", "cluster", "server")
	assertTalosContext(t, talosDefault, "stable")

	if _, err := runCommand(home); err != nil {
		t.Fatalf("re-read materialized configs: %v", err)
	}
}

func TestRepeatedSwitchRefreshesChangedSourcesWithoutRewritingUnchangedConfigs(t *testing.T) {
	home := t.TempDir()
	kubeSource := filepath.Join(home, ".kube", "configs", "stable")
	talosSource := filepath.Join(home, ".talos", "configs", "stable")
	writeFile(t, kubeSource, `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://stable.example.test
contexts:
  - name: admin@stable
    context:
      cluster: stable
`, 0o600)
	writeFile(t, talosSource, `contexts:
  stable:
    endpoints:
      - 10.0.0.1
`, 0o600)

	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("first run() error = %v", err)
	}

	kubeDefault := filepath.Join(home, ".kube", "config")
	talosDefault := filepath.Join(home, ".talos", "config")
	fixedTime := time.Unix(1_700_000_000, 0)
	for _, path := range []string{kubeDefault, talosDefault} {
		if err := os.Chtimes(path, fixedTime, fixedTime); err != nil {
			t.Fatalf("set fixed mtime on %s: %v", path, err)
		}
	}

	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("second run() error = %v", err)
	}
	for _, path := range []string{kubeDefault, talosDefault} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if !info.ModTime().Equal(fixedTime) {
			t.Fatalf("%s was rewritten on unchanged repeated switch: mtime = %v", path, info.ModTime())
		}
	}

	writeFile(t, kubeSource, `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://rotated.example.test
contexts:
  - name: admin@stable
    context:
      cluster: stable
`, 0o600)
	writeFile(t, talosSource, `contexts:
  stable:
    endpoints:
      - 10.0.0.2
`, 0o600)
	if _, err := runCommand(home, "stable"); err != nil {
		t.Fatalf("refresh run() error = %v", err)
	}

	selected := kubernetesNamedEntry(t, kubeDefault, "contexts", "admin@stable")
	clusterName := nestedString(t, selected, "context", "cluster")
	assertNestedString(t, kubernetesNamedEntry(t, kubeDefault, "clusters", clusterName), "https://rotated.example.test", "cluster", "server")
	stableTalos := talosContext(t, talosDefault, "stable")
	endpoints, ok := stableTalos["endpoints"].([]interface{})
	if !ok || len(endpoints) != 1 || endpoints[0] != "10.0.0.2" {
		t.Fatalf("refreshed Talos endpoints = %#v, want [10.0.0.2]", stableTalos["endpoints"])
	}
}

func TestNestedKubernetesContextRequiresItsOwnDependencies(t *testing.T) {
	home := t.TempDir()
	kubeDefault := filepath.Join(home, ".kube", "config")
	writeFile(t, kubeDefault, `apiVersion: v1
kind: Config
current-context: existing
clusters:
  - name: stable
    cluster:
      server: https://unrelated.example.test
users:
  - name: admin
    user:
      token: unrelated-token
contexts:
  - name: existing
    context:
      cluster: stable
      user: admin
`, 0o600)
	writeFile(t, filepath.Join(home, ".kube", "configs", "stable"), `apiVersion: v1
kind: Config
contexts:
  - name: admin@stable
    context:
      cluster: stable
      user: admin
`, 0o600)
	before := readFile(t, kubeDefault)

	_, err := runCommand(home, "stable")
	if err == nil || !strings.Contains(err.Error(), `references missing clusters entry "stable"`) {
		t.Fatalf("run() error = %v, want missing dependency error", err)
	}
	if after := readFile(t, kubeDefault); !bytes.Equal(after, before) {
		t.Fatal("default Kubernetes config changed after dependency error")
	}
}

func TestAmbiguousNestedContextsAreRejected(t *testing.T) {
	home := t.TempDir()
	for _, directory := range []string{"first", "second"} {
		writeFile(t, filepath.Join(home, ".kube", "configs", directory, "kubeconfig"), `apiVersion: v1
kind: Config
clusters:
  - name: stable
    cluster:
      server: https://stable.example.test
contexts:
  - name: admin@stable
    context:
      cluster: stable
`, 0o600)
	}

	_, err := runCommand(home, "stable")
	if err == nil || !strings.Contains(err.Error(), "defined in multiple config files") {
		t.Fatalf("run() error = %v, want ambiguous context error", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".kube", "config")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default config unexpectedly created after ambiguity: %v", err)
	}
}

func TestListContextsWithoutConfigFiles(t *testing.T) {
	output, err := runCommand(t.TempDir())
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	want := "contexts:\n  talos: []\n  kube: []\n"
	if output != want {
		t.Fatalf("output = %q, want %q", output, want)
	}
}

func TestSwitchContext(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		kubernetes *string
		talos      *string
	}{
		{
			name:       "switches both matching contexts",
			target:     "shared",
			kubernetes: stringPointer("shared"),
			talos:      stringPointer("shared"),
		},
		{
			name:       "unsets Talos when only Kubernetes matches",
			target:     "kube-only",
			kubernetes: stringPointer("kube-only"),
		},
		{
			name:   "unsets Kubernetes when only Talos matches",
			target: "talos-only",
			talos:  stringPointer("talos-only"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			home := fixtureHome(t)
			if _, err := runCommand(home, test.target); err != nil {
				t.Fatalf("run() error = %v", err)
			}

			assertTopLevelString(t, filepath.Join(home, ".kube", "config"), "current-context", test.kubernetes)
			assertTopLevelString(t, filepath.Join(home, ".talos", "config"), "context", test.talos)

			talos := readMapping(t, filepath.Join(home, ".talos", "config"))
			contexts := talos["contexts"].(map[string]interface{})
			shared := contexts["shared"].(map[string]interface{})
			if shared["ca"] != "keep-me" {
				t.Fatalf("unrelated Talos data was changed: %#v", shared)
			}

			assertMode(t, filepath.Join(home, ".kube", "config"), 0o640)
			assertMode(t, filepath.Join(home, ".talos", "config"), 0o600)
		})
	}
}

func TestSwitchContextFromSubdirectories(t *testing.T) {
	home := fixtureHome(t)
	nestedKubePath := filepath.Join(home, ".kube", "clusters", "nested", "kubeconfig.yaml")
	nestedTalosPath := filepath.Join(home, ".talos", "clusters", "nested", "talosconfig")

	output, err := runCommand(home, "nested-shared")
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if output != "Switched to context \"nested-shared\".\n" {
		t.Fatalf("switch output = %q", output)
	}

	kubeDefault := filepath.Join(home, ".kube", "config")
	talosDefault := filepath.Join(home, ".talos", "config")
	assertTopLevelString(t, nestedKubePath, "current-context", stringPointer("nested-kube"))
	assertTopLevelString(t, nestedTalosPath, "context", stringPointer("nested-talos"))
	assertTopLevelString(t, kubeDefault, "current-context", stringPointer("nested-shared"))
	assertTopLevelString(t, talosDefault, "context", stringPointer("nested-shared"))
	assertKubernetesNamedEntry(t, kubeDefault, "contexts", "shared")
	assertKubernetesNamedEntry(t, kubeDefault, "contexts", "nested-shared")
	assertKubernetesNamedEntry(t, kubeDefault, "clusters", "nested-shared")
	assertTalosContext(t, talosDefault, "shared")
	assertTalosContext(t, talosDefault, "nested-shared")
}

func TestNestedSinglePlatformContextUnsetsOtherPlatform(t *testing.T) {
	home := fixtureHome(t)
	nestedKubePath := filepath.Join(home, ".kube", "clusters", "nested", "kubeconfig.yaml")
	nestedTalosPath := filepath.Join(home, ".talos", "clusters", "nested", "talosconfig")

	if _, err := runCommand(home, "nested-kube"); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	assertTopLevelString(t, nestedKubePath, "current-context", stringPointer("nested-kube"))
	assertTopLevelString(t, filepath.Join(home, ".kube", "config"), "current-context", stringPointer("nested-kube"))
	assertKubernetesNamedEntry(t, filepath.Join(home, ".kube", "config"), "contexts", "nested-kube")
	assertTopLevelString(t, filepath.Join(home, ".talos", "config"), "context", nil)
	assertTopLevelString(t, nestedTalosPath, "context", stringPointer("nested-talos"))
}

func TestKubernetesCacheDirectoriesAreSkipped(t *testing.T) {
	home := fixtureHome(t)
	writeFile(t, filepath.Join(home, ".kube", "cache", "config"), "not: [valid", 0o600)
	writeFile(t, filepath.Join(home, ".kube", "http-cache", "config"), "not: [valid", 0o600)

	if _, err := runCommand(home); err != nil {
		t.Fatalf("run() error = %v", err)
	}
}

func TestUnknownContextDoesNotModifyConfigs(t *testing.T) {
	home := fixtureHome(t)
	kubePath := filepath.Join(home, ".kube", "config")
	talosPath := filepath.Join(home, ".talos", "config")
	kubeBefore := readFile(t, kubePath)
	talosBefore := readFile(t, talosPath)

	_, err := runCommand(home, "missing")
	if err == nil || !strings.Contains(err.Error(), `context "missing" not found`) {
		t.Fatalf("run() error = %v, want context-not-found error", err)
	}

	if got := readFile(t, kubePath); !bytes.Equal(got, kubeBefore) {
		t.Fatal("Kubernetes config changed for an unknown context")
	}
	if got := readFile(t, talosPath); !bytes.Equal(got, talosBefore) {
		t.Fatal("Talos config changed for an unknown context")
	}
}

func TestCompletion(t *testing.T) {
	home := fixtureHome(t)

	script, err := runCommand(home, "completion", "bash")
	if err != nil {
		t.Fatalf("completion bash error = %v", err)
	}
	for _, fragment := range []string{"_tkctx_completion", "__complete", "complete -F _tkctx_completion tkctx", `COMPREPLY+=("zsh")`} {
		if !strings.Contains(script, fragment) {
			t.Errorf("bash completion script does not contain %q", fragment)
		}
	}

	zshScript, err := runCommand(home, "completion", "zsh")
	if err != nil {
		t.Fatalf("completion zsh error = %v", err)
	}
	for _, fragment := range []string{"#compdef tkctx", "__complete", "compadd -- bash zsh", "compdef _tkctx tkctx"} {
		if !strings.Contains(zshScript, fragment) {
			t.Errorf("zsh completion script does not contain %q", fragment)
		}
	}

	candidates, err := runCommand(home, "__complete", "nested-")
	if err != nil {
		t.Fatalf("internal completion error = %v", err)
	}
	want := "nested-kube\nnested-shared\nnested-talos\n"
	if candidates != want {
		t.Fatalf("completion candidates = %q, want %q", candidates, want)
	}
}

func TestHelpUsesShortNameAndTagline(t *testing.T) {
	output, err := runCommand(t.TempDir(), "--help")
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if !strings.HasPrefix(output, "tkctx ") {
		t.Fatalf("help does not start with tkctx: %s", output)
	}
	if strings.Contains(output, "TalosKubernetesContext") {
		t.Fatalf("help contains the full name: %s", output)
	}
	if !strings.HasSuffix(output, "🤖 Hail the robots!\n") {
		t.Fatalf("help does not end with the tagline: %s", output)
	}
}

func TestMalformedConfigIsReported(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".kube", "config"), "contexts:\n  invalid: {}\n", 0o600)

	_, err := runCommand(home)
	if err == nil || !strings.Contains(err.Error(), "contexts must be a sequence") {
		t.Fatalf("run() error = %v, want malformed-contexts error", err)
	}
}

func fixtureHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".kube", "config"), kubeFixture, 0o640)
	writeFile(t, filepath.Join(home, ".kube", "clusters", "nested", "kubeconfig.yaml"), nestedKubeFixture, 0o600)
	writeFile(t, filepath.Join(home, ".talos", "config"), talosFixture, 0o600)
	writeFile(t, filepath.Join(home, ".talos", "clusters", "nested", "talosconfig"), nestedTalosFixture, 0o600)
	return home
}

func runCommand(home string, args ...string) (string, error) {
	var output bytes.Buffer
	err := run(args, home, &output)
	return output.String(), err
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod fixture: %v", err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func readMapping(t *testing.T, path string) map[string]interface{} {
	t.Helper()
	var mapping map[string]interface{}
	if err := yaml.Unmarshal(readFile(t, path), &mapping); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return mapping
}

func assertTopLevelString(t *testing.T, path, key string, want *string) {
	t.Helper()
	mapping := readMapping(t, path)
	value, exists := mapping[key]
	if want == nil {
		if exists {
			t.Fatalf("%s in %s = %#v, want unset", key, path, value)
		}
		return
	}
	if !exists || value != *want {
		t.Fatalf("%s in %s = %#v, want %q", key, path, value, *want)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("mode of %s = %o, want %o", path, got, want)
	}
}

func assertKubernetesNamedEntry(t *testing.T, path, collection, name string) {
	t.Helper()
	_ = kubernetesNamedEntry(t, path, collection, name)
}

func kubernetesNamedEntry(t *testing.T, path, collection, name string) map[string]interface{} {
	t.Helper()
	mapping := readMapping(t, path)
	entries, ok := mapping[collection].([]interface{})
	if !ok {
		t.Fatalf("%s in %s = %#v, want a sequence", collection, path, mapping[collection])
	}
	for _, rawEntry := range entries {
		entry, ok := rawEntry.(map[string]interface{})
		if ok && entry["name"] == name {
			return entry
		}
	}
	t.Fatalf("%s %q not found in %s", collection, name, path)
	return nil
}

func assertNestedString(t *testing.T, mapping map[string]interface{}, want string, keys ...string) {
	t.Helper()
	if got := nestedString(t, mapping, keys...); got != want {
		t.Fatalf("value at %s = %q, want %q", strings.Join(keys, "."), got, want)
	}
}

func nestedString(t *testing.T, mapping map[string]interface{}, keys ...string) string {
	t.Helper()
	var current interface{} = mapping
	for _, key := range keys {
		nested, ok := current.(map[string]interface{})
		if !ok {
			t.Fatalf("value before key %q = %#v, want a mapping", key, current)
		}
		current, ok = nested[key]
		if !ok {
			t.Fatalf("key %q not found in %#v", key, nested)
		}
	}
	value, ok := current.(string)
	if !ok {
		t.Fatalf("value at %s = %#v, want a string", strings.Join(keys, "."), current)
	}
	return value
}

func assertTalosContext(t *testing.T, path, name string) {
	t.Helper()
	_ = talosContext(t, path, name)
}

func talosContext(t *testing.T, path, name string) map[string]interface{} {
	t.Helper()
	mapping := readMapping(t, path)
	contexts, ok := mapping["contexts"].(map[string]interface{})
	if !ok {
		t.Fatalf("contexts in %s = %#v, want a mapping", path, mapping["contexts"])
	}
	context, ok := contexts[name].(map[string]interface{})
	if !ok {
		t.Fatalf("Talos context %q in %s = %#v, want a mapping", name, path, contexts[name])
	}
	return context
}

func stringPointer(value string) *string {
	return &value
}
