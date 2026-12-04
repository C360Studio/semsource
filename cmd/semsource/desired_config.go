package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/c360studio/semengine/component"
	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/config"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

func prepareComponentRegistry(ctx context.Context, cfg *config.Config, manager *semconfig.Manager, nc *natsclient.Client, discovery ...sourcemanifest.DiscoveryWatch) (*component.Registry, error) {
	registry := component.NewRegistry()
	scopes, versions, err := sourceScopeSystems(manager.GetConfig().Get().Components)
	if err != nil {
		return nil, err
	}
	ingest := ingestHandlerConfig(cfg, manager)
	ingest.Discovery = discovery
	ingest.ReadDesired, err = readDesiredConfig(ctx, nc, cfg.Namespace, cfg.PlatformStem())
	if err != nil {
		return nil, err
	}
	// The retained registry, not the file's: it is the one boot applies, so the
	// embedder resolves the endpoint the running composition was retained with.
	wiring := componentWiring{Ingest: &ingest, ScopeSystems: scopes, ConfiguredVersions: versions, ModelRegistry: manager.GetConfig().Get().ModelRegistry,
		APIToken: os.Getenv(apiTokenEnv)}
	if err := registerComponentFactories(registry, wiring); err != nil {
		return nil, err
	}
	if err := requireRegisteredFactories(registry, manager.GetConfig().Get().Components); err != nil {
		return nil, err
	}
	return registry, nil
}

// requireRegisteredFactories fails boot when an enabled component names a
// factory nobody registered. The pinned ComponentManager logs such a component
// and skips it, so without this check a dropped registration boots a service
// that silently lacks the component.
func requireRegisteredFactories(registry *component.Registry, components semconfig.ComponentConfigs) error {
	factories := registry.ListFactories()
	for instance, cc := range components {
		if !cc.Enabled {
			continue
		}
		if _, ok := factories[cc.Name]; !ok {
			return fmt.Errorf("component %q names unregistered factory %q", instance, cc.Name)
		}
	}
	return nil
}

// readDesiredConfig observes existing ConfigManager authority after ambiguous writes.
func readDesiredConfig(ctx context.Context, client *natsclient.Client, org, stem string) (func(context.Context, string) (types.ComponentConfig, bool, error), error) {
	bucket, err := semconfig.BucketName(org, stem)
	if err != nil {
		return nil, err
	}
	reader, err := kvcatalog.OpenCatalogReader(ctx, client, bucket)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, handle string) (types.ComponentConfig, bool, error) {
		var cc types.ComponentConfig
		entry, err := reader.Get(ctx, "components."+strings.ReplaceAll(handle, " ", "_"))
		if err != nil {
			if natsclient.IsKVNotFoundError(err) {
				return cc, false, nil
			}
			return cc, false, err
		}
		if err := json.Unmarshal(entry.Value(), &cc); err != nil {
			return cc, false, err
		}
		return cc, true, nil
	}, nil
}
