package mcpgateway

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/c360studio/semengine/component"
)

// mcpGatewaySchema is the config schema derived from Config.
var mcpGatewaySchema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))

// RegistryInterface is the minimal registry surface needed to register.
type RegistryInterface interface {
	Register(component.Registration) error
}

// Register registers the mcp-gateway component factory. allowedRoots is the
// filesystem-root allowlist every gateway it builds enforces on add_source.
func Register(registry RegistryInterface, allowedRoots []string) error {
	if registry == nil {
		return fmt.Errorf("registry cannot be nil")
	}
	return registry.Register(component.Registration{
		Name: "mcp-gateway",
		Factory: func(raw json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
			return NewComponent(raw, deps, allowedRoots)
		},
		Ports:       DeclarePorts,
		Schema:      mcpGatewaySchema,
		Type:        "processor",
		Protocol:    "mcp",
		Domain:      "semsource",
		Description: "MCP gateway exposing source-registration tools over Streamable HTTP",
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
	return component.PortConfig{}, nil
}
