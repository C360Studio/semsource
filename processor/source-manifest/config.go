// Package sourcemanifest provides the source-manifest component for semsource.
// It serves the manifest of configured sources and the ingestion status in
// response to NATS request/reply queries on graph.query.* and over HTTP.
package sourcemanifest

import "fmt"

// Config holds configuration for the source-manifest component.
type Config struct {
	// Namespace is the organization namespace (e.g. "acme").
	Namespace string `json:"namespace" schema:"type:string,description:Organization namespace,category:basic,required"`

	// Sources is the resolved list of configured source entries.
	Sources []ManifestSource `json:"sources" schema:"type:array,description:Configured source entries,category:basic,required"`

	// ExpectedSourceCount is the number of source components to wait for
	// before declaring seed-complete. Set by run.go during config construction.
	ExpectedSourceCount int `json:"expected_source_count" schema:"type:int,description:Number of source components to expect,category:advanced"`

	// SeedTimeout is how long to wait for all sources to report before
	// marking status as degraded. Defaults to "120s".
	SeedTimeout string `json:"seed_timeout,omitempty" schema:"type:string,description:Timeout waiting for all sources to report,category:advanced"`

	// HeartbeatInterval is how often the served status is refreshed while no
	// source reports. Defaults to "30s".
	HeartbeatInterval string `json:"heartbeat_interval,omitempty" schema:"type:string,description:How often the served status is refreshed,category:advanced"`

	// SemanticEnabled reports whether the composition runs a search index
	// (graph-lexical at tier 0). Nil defaults to true; false reports
	// semantic_index as disabled (not_enabled) and code_search as unsupported
	// (not_enabled) without polling GRAPH_STATUS/graph-lexical.
	SemanticEnabled *bool `json:"semantic_enabled,omitempty" schema:"type:bool,description:Whether semantic embedding is enabled in the composition,default:true,category:advanced"`

	// EmbeddingEnabled reports that the composition runs graph-embedding
	// (tier 1). The semantic index is then ready only while graph-lexical and
	// graph-embedding both report ready. That is index coverage, not provider
	// liveness: a provider lost after catch-up can still read ready, and each
	// answer reports it through merge.honoured.
	EmbeddingEnabled bool `json:"embedding_enabled,omitempty" schema:"type:bool,description:Whether the composition runs graph-embedding (tier 1),default:false,category:advanced"`

	// Discovered records the component names boot-time discovery admitted,
	// per discovering parent. The next boot owns exactly these names: it
	// retires the ones nothing discovers any more, including those of a
	// parent that left the configuration (source-discovery spec).
	Discovered []DiscoveredRecord `json:"discovered,omitempty" schema:"type:array,description:Component names admitted by boot-time discovery per parent,category:advanced"`
}

// DiscoveredRecord is the component names one discovering parent's
// discovery admitted: Kind "branch" or "submodule", Parent the source's URL
// or path.
type DiscoveredRecord struct {
	Parent     string   `json:"parent"`
	Kind       string   `json:"kind"`
	Components []string `json:"components"`
}

func (c *Config) semanticEnabled() bool {
	return c.SemanticEnabled == nil || *c.SemanticEnabled
}

// ManifestSource is the external-facing representation of a configured source.
// It retains source identity inputs so persisted desired configuration can
// match exact component handles after a restart or partial-write retry.
type ManifestSource struct {
	Type           string   `json:"type"`
	Path           string   `json:"path,omitempty"`
	Paths          []string `json:"paths,omitempty"`
	URL            string   `json:"url,omitempty"`
	URLs           []string `json:"urls,omitempty"`
	Language       string   `json:"language,omitempty"`
	Languages      []string `json:"languages,omitempty"`
	Project        string   `json:"project,omitempty"`
	Version        string   `json:"version,omitempty"`
	BranchSlug     string   `json:"branch_slug,omitempty"`
	InstanceSuffix string   `json:"instance_suffix,omitempty"`
	Bucket         string   `json:"bucket,omitempty"`
	Prefix         string   `json:"prefix,omitempty"`
	Endpoint       string   `json:"endpoint,omitempty"`
	Region         string   `json:"region,omitempty"`
	PathStyle      bool     `json:"path_style,omitempty"`
	Branch         string   `json:"branch,omitempty"`
	Watch          bool     `json:"watch"`
	PollInterval   string   `json:"poll_interval,omitempty"`
	IndexInterval  string   `json:"index_interval,omitempty"`

	// AdmittedOver is the external route that admitted the source under
	// source_roots. Every boot checks such an entry again (RecheckAdmitted).
	// Empty for the file's, discovered, and in-mesh sources, which are trusted.
	AdmittedOver Route `json:"admitted_over,omitempty"`

	// OperatorPaths are the paths the operator had registered under this
	// source before an external add took the entry over: boot trusts them.
	OperatorPaths []string `json:"operator_paths,omitempty"`
}

// Validate checks the configuration for errors.
func (c *Config) Validate() error {
	if c.Namespace == "" {
		return fmt.Errorf("namespace is required")
	}
	// graph-embedding is merged with the word index; without the word index
	// there is no tier 1 semantic index to report.
	if c.EmbeddingEnabled && !c.semanticEnabled() {
		return fmt.Errorf("embedding_enabled needs semantic_enabled: tier 1 merges graph-embedding with the word index")
	}
	return nil
}

// DefaultConfig returns the default configuration for the source-manifest component.
func DefaultConfig() Config {
	return Config{
		SeedTimeout:       "120s",
		HeartbeatInterval: "30s",
	}
}
