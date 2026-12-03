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
func TestRegisterSetsConfiguredVersions(t *testing.T) {
	deps := component.Dependencies{Platform: types.PlatformMeta{Org: "acme", Platform: "test"}}
	raw := json.RawMessage(`{"prefix":"acme.test","max_entities":7}`)
	for _, tt := range []struct {
		name     string
		versions []map[string][]string
		want     map[string][]string
	}{
		{name: "boot versions", versions: []map[string][]string{{"a": {"v1", "v2"}}}, want: map[string][]string{"a": {"v1", "v2"}}},
		{name: "none supplied"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reg := &captureRegistry{}
			if err := Register(reg, tt.versions...); err != nil {
				t.Fatal(err)
			}
			d, err := reg.reg.Factory(raw, deps)
			if err != nil {
				t.Fatal(err)
			}
			cfg := d.(*Component).config
			if !reflect.DeepEqual(cfg.ConfiguredVersions, tt.want) || cfg.Prefix != "acme.test" || cfg.MaxEntities != 7 {
				t.Fatalf("config = %+v; want versions %v, prefix acme.test, max_entities 7", cfg, tt.want)
			}
		})
	}
}
