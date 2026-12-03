package supersession

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/c360studio/semengine/component"
)

// supersessionSchema is the generated config schema for the component.
var supersessionSchema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))

// RegistryInterface is the minimal registry surface needed for registration.
type RegistryInterface interface {
	Register(component.Registration) error
}

// Register registers the supersession component with the given registry.
// versions, when given, is the boot project-to-versions map the composition
// root read from the enabled ast-source watch paths; the factory sets it as
// the component's ConfiguredVersions.
func Register(registry RegistryInterface, versions ...map[string][]string) error {
	if registry == nil {
		return fmt.Errorf("registry cannot be nil")
	}
	return registry.Register(component.Registration{
		Name: "supersession",
		Factory: func(raw json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
			if len(versions) == 0 {
				return NewComponent(raw, deps)
			}
			cfg := DefaultConfig()
			if err := json.Unmarshal(raw, &cfg); err != nil {
				return nil, fmt.Errorf("decode config: %w", err)
			}
			cfg.ConfiguredVersions = versions[0]
			effective, err := json.Marshal(cfg)
			if err != nil {
				return nil, err
			}
			return NewComponent(effective, deps)
		},
		Ports:       DeclarePorts,
		Schema:      supersessionSchema,
		Type:        "processor",
		Protocol:    "lineage",
		Domain:      "semsource",
		Description: "Relates code entities across versions with directional supersession lineage edges",
		Version:     "0.1.0",
	})
}

// DeclarePorts reports the constructor's ports without acquiring runtime resources.
func DeclarePorts(raw json.RawMessage, _ string) (component.PortConfig, error) {
	cfg := DefaultConfig()
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return component.PortConfig{}, fmt.Errorf("decode config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return component.PortConfig{}, err
	}
	if cfg.Ports == nil {
		return component.PortConfig{Inputs: sourceProjectionPorts()}, nil
	}
	return component.PortConfig{Inputs: sourceProjectionPorts(), Outputs: cfg.Ports.Outputs}, nil
}
