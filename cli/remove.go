package cli

import (
	"fmt"
	"strings"

	"github.com/c360studio/semsource/config"
)

// Remove lets the user remove a source from the config.
// If index is >= 0, it removes that source directly (non-interactive).
// Otherwise it shows a numbered list and prompts for selection.
func Remove(term *Term, configPath string, index int) error {
	if configPath == "" {
		configPath = defaultConfigPath
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// A config without sources does not load, so writing one would leave a file
	// that no command, `semsource add` included, can open again (#465).
	if len(cfg.Sources) == 1 {
		return fmt.Errorf("cannot remove the only source (%s) from %s: a config needs at least one; "+
			"run `semsource add` for its replacement first, then remove this one", cfg.Sources[0].Type, configPath)
	}

	if index < 0 {
		// Interactive: show list and prompt.
		var labels []string
		for i, s := range cfg.Sources {
			loc := sourceLocation(s)
			if loc == "" {
				loc = strings.Join(s.Paths, ", ")
			}
			labels = append(labels, fmt.Sprintf("[%d] %s  %s", i+1, s.Type, truncate(loc, 40)))
		}

		term.Header("Remove a source")
		index = term.Select("Which source to remove?", labels)
	}

	if index < 0 || index >= len(cfg.Sources) {
		return fmt.Errorf("invalid source index %d (have %d sources)", index+1, len(cfg.Sources))
	}

	removed := cfg.Sources[index]
	cfg.Sources = append(cfg.Sources[:index], cfg.Sources[index+1:]...)
	// A deployment that has booted keeps its retained configuration until the
	// file's revision is higher, so the removal applies on the next boot.
	cfg.ConfigRevision++

	if err := config.WriteSources(configPath, cfg.Sources, cfg.ConfigRevision); err != nil {
		return err
	}

	term.Success(fmt.Sprintf("Removed %s source from %s", removed.Type, configPath))
	return nil
}
