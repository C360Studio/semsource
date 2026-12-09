package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"
)

func scopeComponent(factory, raw string) types.ComponentConfig {
	return types.ComponentConfig{Name: factory, Enabled: true, Config: json.RawMessage(raw)}
}

// spec: fusion-gateway / Domain-scoped NL retrieval per lens
func TestSourceScopeSystemsIncludesEveryAdmittedSource(t *testing.T) {
	components := semconfig.ComponentConfigs{
		"ast":             scopeComponent("ast-source", `{"watch_paths":[{"project":"Core/API","version":"v1.2"},{"project":"Core/API","version":"v1.2"},{"project":"other","version":""}]}`),
		"docs-paths":      scopeComponent("doc-source", `{"paths":["/workspace/Manuals","/workspace/Guides"]}`),
		"docs-project":    scopeComponent("doc-source", `{"paths":["/ignored/Path"],"project":"Canonical/Docs"}`),
		"config-paths":    scopeComponent("cfgfile-source", `{"paths":["/workspace/PackageConfig"]}`),
		"config-project":  scopeComponent("cfgfile-source", `{"paths":["/ignored/Path"],"project":"Canonical/Config"}`),
		"urls":            scopeComponent("url-source", `{"urls":["https://EXAMPLE.org:8443/guide","https://docs.example.org/other","https://example.org/again"]}`),
		"objects-project": scopeComponent("objectstore-source", `{"bucket":"ignored","project":"Reports/API","version":"v2.0"}`),
		"objects-bucket":  scopeComponent("objectstore-source", `{"bucket":"ReportsBucket","version":"2026.09"}`),
		"git":             scopeComponent("git-source", `{"url":"https://example.org/ignored.git"}`),
		"media":           scopeComponent("image-source", `{"paths":["/ignored/media"]}`),
	}
	got, _, err := sourceScopeSystems(components)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"code": {"Core-API-v1-2", "other"},
		"docs": {"Canonical-Docs", "Guides", "Manuals", "Reports-API-v2-0", "ReportsBucket-2026-09", "canonical-config", "docs-example-org", "example-org", "packageconfig"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scope systems=%v; want %v", got, want)
	}
}

// spec: fusion-gateway / Domain-scoped NL retrieval per lens
func TestSourceScopeSystemsUsesPersistedNextBootSources(t *testing.T) {
	// The file config need not know a source registered at runtime. The caller
	// supplies the effective desired map selected from KV after Manager.Start.
	desired := semconfig.ComponentConfigs{
		"file-docs":        scopeComponent("doc-source", `{"paths":["/workspace/manual"]}`),
		"registered-later": scopeComponent("ast-source", `{"watch_paths":[{"project":"runtime/service","version":"v3"}]}`),
	}
	persisted, err := json.Marshal(desired)
	if err != nil {
		t.Fatal(err)
	}
	var nextBoot semconfig.ComponentConfigs
	if err = json.Unmarshal(persisted, &nextBoot); err != nil {
		t.Fatal(err)
	}
	got, _, err := sourceScopeSystems(nextBoot)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got["code"], []string{"runtime-service-v3"}) || !reflect.DeepEqual(got["docs"], []string{"manual"}) {
		t.Fatalf("persisted source absent from next-boot lens scopes: %v", got)
	}
	// Removing desired activation must not retain a stale source prefix. An
	// empty slice lets the factory install its explicit deny-all scope.
	disabled := nextBoot["registered-later"]
	disabled.Enabled = false
	nextBoot["registered-later"] = disabled
	got, _, err = sourceScopeSystems(nextBoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(got["code"]) != 0 {
		t.Fatalf("disabled source remains admitted: %v", got)
	}
}

// spec: fusion-gateway / Domain-scoped NL retrieval per lens
func TestSourceScopeSystemsRejectsMalformedAdmittedConfig(t *testing.T) {
	for _, factory := range []string{"ast-source", "doc-source", "cfgfile-source", "url-source", "objectstore-source"} {
		t.Run(factory, func(t *testing.T) {
			_, _, err := sourceScopeSystems(semconfig.ComponentConfigs{"broken": scopeComponent(factory, `{"paths":`)})
			if err == nil {
				t.Fatal("malformed admitted config did not fail closed")
			}
		})
	}
}

// spec: fusion-gateway / Domain-scoped NL retrieval per lens
func TestSourceScopeSystemsIgnoresNonAdmittedAndDisabledConfigs(t *testing.T) {
	disabled := scopeComponent("ast-source", `broken`)
	disabled.Enabled = false
	got, _, err := sourceScopeSystems(semconfig.ComponentConfigs{"disabled": disabled, "unrelated": scopeComponent("graph-query", `broken`)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got["code"]) != 0 || len(got["docs"]) != 0 {
		t.Fatalf("non-admitted sources expanded scope: %v", got)
	}
}

// spec: fusion-gateway / Domain-scoped NL retrieval per lens
func TestSourceScopeSystemsBoundsURLHostname(t *testing.T) {
	host := strings.Repeat("a", 60) + "." + strings.Repeat("b", 39) + ".example"
	raw, err := json.Marshal(map[string][]string{"urls": {"https://" + host + "/path"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := sourceScopeSystems(semconfig.ComponentConfigs{"url": scopeComponent("url-source", string(raw))})
	if err != nil {
		t.Fatal(err)
	}
	// Same frozen hostname/system pair asserted by the URL entity producer.
	want := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbb-1c9468"
	if !reflect.DeepEqual(got["docs"], []string{want}) {
		t.Fatalf("URL scope %v does not match producer system %q", got["docs"], want)
	}
}

// spec: version-change-detection / Version diff reads only the requested versions and names the versions to try
func TestSourceScopeSystemsCollectsConfiguredVersions(t *testing.T) {
	disabled := scopeComponent("ast-source", `{"watch_paths":[{"project":"off","version":"v9"}]}`)
	disabled.Enabled = false
	_, got, err := sourceScopeSystems(semconfig.ComponentConfigs{
		"ast-a":    scopeComponent("ast-source", `{"watch_paths":[{"project":"a","version":"v2"},{"project":"a","version":""},{"project":"b","version":"1.0"}]}`),
		"ast-b":    scopeComponent("ast-source", `{"watch_paths":[{"project":"a","version":"v1"},{"project":"a","version":"v2"}]}`),
		"disabled": disabled,
		"objects":  scopeComponent("objectstore-source", `{"bucket":"reports","version":"v3"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"a": {"v1", "v2"}, "b": {"1.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("configured versions = %v; want %v", got, want)
	}
}

// An ast-source's code-lens scope is the system its entities are published
// under, which at the length cap differs from ScopedSystemSlug when the cut
// lands on a hyphen (#645). The expected value is hand-derived: the join is 85
// bytes, byte 72 is '-', and its sha256 begins 96682a.
//
// spec: fusion-gateway / Domain-scoped NL retrieval per lens
func TestSourceScopeSystemsUsesPublishedCodeSystemAtTheCap(t *testing.T) {
	components := semconfig.ComponentConfigs{
		"ast": scopeComponent("ast-source", `{"watch_paths":[{"project":"tmp-testintegration-submoduleexpansionseedsscopedentities5106086-001-sub","version":"0cb8ab0c4f1e"}]}`),
	}
	got, _, err := sourceScopeSystems(components)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tmp-testintegration-submoduleexpansionseedsscopedentities5106086-001-sub-96682a"}
	if !reflect.DeepEqual(got["code"], want) {
		t.Fatalf("code scope = %v; want %v", got["code"], want)
	}
}
