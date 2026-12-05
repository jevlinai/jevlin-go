package main

import (
	"strings"
	"testing"
)

func TestPluginManifestVersionsReadBothShapes(t *testing.T) {
	v, err := PluginManifestVersions("plugin.json", []byte(`{"name":"jevlin","version":"0.4.3","keywords":["x"]}`))
	if err != nil || strings.Join(v, ",") != "0.4.3" {
		t.Fatalf("plugin manifest: %v %v", v, err)
	}
	v, err = PluginManifestVersions(".claude-plugin/marketplace.json", []byte(`{"name":"jevlin","plugins":[{"name":"jevlin","source":"./plugin","version":"0.4.3"}]}`))
	if err != nil || strings.Join(v, ",") != "0.4.3" {
		t.Fatalf("marketplace manifest: %v %v", v, err)
	}
	for _, bad := range []string{`{"name":"jevlin"}`, `{"plugins":[{"name":"jevlin"}]}`, `not json`} {
		if _, err := PluginManifestVersions("plugin.json", []byte(bad)); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

func TestCheckPluginManifestVersionRefusesAStaleOne(t *testing.T) {
	v := ReleaseVersion{Major: 0, Minor: 4, Patch: 4}
	if err := CheckPluginManifestVersion("plugin.json", []byte(`{"version":"0.4.4"}`), v); err != nil {
		t.Fatal(err)
	}
	err := CheckPluginManifestVersion(".claude-plugin/marketplace.json", []byte(`{"plugins":[{"name":"jevlin","version":"0.4.3"}]}`), v)
	if err == nil || !strings.Contains(err.Error(), "0.4.3") || !strings.Contains(err.Error(), "marketplace.json") {
		t.Fatalf("a stale marketplace entry was accepted, or the refusal does not say which: %v", err)
	}
}

// The marketplace lists the hosted plugin from another repository, which
// versions itself. It must not be held to this release's tag, and a local
// entry beside it still must.
func TestRemoteMarketplaceEntryIsNotHeldToTheTag(t *testing.T) {
	remote := `{"source":"git-subdir","url":"https://github.com/example/other.git","path":"p"}`
	manifest := `{"plugins":[{"name":"jevlin","source":"./plugin","version":"0.4.4"},` +
		`{"name":"other","source":` + remote + `,"version":"0.1.0"}]}`
	v := ReleaseVersion{Major: 0, Minor: 4, Patch: 4}
	if err := CheckPluginManifestVersion("marketplace.json", []byte(manifest), v); err != nil {
		t.Fatalf("a remote entry at its own version was refused: %v", err)
	}
	stale := `{"plugins":[{"name":"jevlin","source":"./plugin","version":"0.4.3"},` +
		`{"name":"other","source":` + remote + `,"version":"0.1.0"}]}`
	if err := CheckPluginManifestVersion("marketplace.json", []byte(stale), v); err == nil {
		t.Fatal("a stale local entry was accepted beside a remote one")
	}
	local := `{"plugins":[{"name":"x","source":{"source":"local","path":"./plugin"},"version":"0.4.3"}]}`
	if err := CheckPluginManifestVersion("marketplace.json", []byte(local), v); err == nil {
		t.Fatal("a local object source was treated as remote")
	}
}
