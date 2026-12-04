package supersession

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/types"
)

type captureRegistry struct{ reg component.Registration }

func (r *captureRegistry) Register(reg component.Registration) error {
	r.reg = reg
	return nil
}

// spec: version-change-detection / Version diff reads only the requested versions and names the versions to try
func TestConfiguredVersionsComeOnlyFromTheBootSnapshot(t *testing.T) {
	deps := component.Dependencies{Platform: types.PlatformMeta{Org: "acme", Platform: "test"}}
	// A raw value must never be offered as a source's version setting.
	raw := json.RawMessage(`{"prefix":"acme.test","max_entities":7,"configured_versions":{"a":["test-value"]}}`)

	build := func(versions ...map[string][]string) *Component {
		t.Helper()
		reg := &captureRegistry{}
		if err := Register(reg, versions...); err != nil {
			t.Fatal(err)
		}
		d, err := reg.reg.Factory(raw, deps)
		if err != nil {
			t.Fatal(err)
		}
		return d.(*Component)
	}
	direct, err := NewComponent(raw, deps)
	if err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		c    *Component
		want map[string][]string
	}{
		"factory with the boot snapshot": {build(map[string][]string{"a": {"v1", "v2"}}), map[string][]string{"a": {"v1", "v2"}}},
		"factory without a snapshot":     {build(), nil},
		"constructor":                    {direct.(*Component), nil},
	} {
		if !reflect.DeepEqual(tt.c.configuredVersions, tt.want) || tt.c.config.Prefix != "acme.test" || tt.c.config.MaxEntities != 7 {
			t.Errorf("%s: versions=%v prefix=%q max=%d; want %v, acme.test, 7", name, tt.c.configuredVersions, tt.c.config.Prefix, tt.c.config.MaxEntities, tt.want)
		}
		if got := retryHint(tt.c.configuredVersions, "a"); tt.want == nil && got != "no source declares a version; "+hintSuffix {
			t.Errorf("%s: hint = %q; want no configured versions", name, got)
		}
	}
	if _, ok := supersessionSchema.Properties["configured_versions"]; ok {
		t.Error("the generated schema advertises configured_versions")
	}
}
