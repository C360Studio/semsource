// Command semsource is the SemSource graph ingestion service.
//
// It reads a JSON config file, ingests configured sources through registered
// handlers, normalizes the results into governed entity-state payloads, and
// publishes them to the SemStreams graph stack.
//
// Usage:
//
//	semsource init        Interactive setup wizard
//	semsource run         Start the ingestion engine
//	semsource add         Add a source to existing config
//	semsource remove      Remove a source from config
//	semsource sources     List configured sources
//	semsource validate    Check config without starting
//	semsource version     Print version and commit
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"

	"github.com/c360studio/semsource/cli"
)

// buildIdentity returns the version and commit the Go toolchain stamped into
// the binary. Every build path relies on this one stamp (#470): the exact tag on
// a tagged commit, a pseudo-version otherwise, "+dirty" on a modified tree. A
// build without git metadata is version "dev". The commit is empty there and for
// `go install ...@<tag>`, since the module proxy does not carry it.
func buildIdentity(info *debug.BuildInfo) (version, commit string) {
	version = "dev"
	if info == nil {
		return version, ""
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		version = v
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			commit = s.Value
		}
	}
	return version, commit
}

// versionLine is what `semsource version` prints.
func versionLine(info *debug.BuildInfo) string {
	version, commit := buildIdentity(info)
	if commit == "" {
		return "semsource " + version
	}
	return fmt.Sprintf("semsource %s (%s)", version, commit)
}

func main() {
	if err := dispatch(); err != nil {
		fmt.Fprintf(os.Stderr, "semsource: %v\n", err)
		os.Exit(1)
	}
}

func dispatch() error {
	if len(os.Args) < 2 {
		// No subcommand: run if config exists, otherwise offer setup.
		if _, err := os.Stat("semsource.json"); err == nil {
			return runCmd(nil)
		}
		term := cli.NewTerm(os.Stdin, os.Stdout)
		term.Header("Welcome to SemSource")
		term.Info("No semsource.json found in the current directory.")
		fmt.Fprintln(os.Stdout)
		if term.Confirm("Run the setup wizard?", true) {
			return cli.Init(term, "semsource.json")
		}
		fmt.Fprintln(os.Stdout)
		usage()
		return nil
	}

	switch os.Args[1] {
	case "init":
		return initCmd(os.Args[2:])
	case "run":
		return runCmd(os.Args[2:])
	case "add":
		return addCmd(os.Args[2:])
	case "remove":
		return removeCmd(os.Args[2:])
	case "sources":
		return sourcesCmd(os.Args[2:])
	case "validate":
		return validateCmd(os.Args[2:])
	case "version":
		info, _ := debug.ReadBuildInfo()
		fmt.Println(versionLine(info))
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		fmt.Fprintf(os.Stderr, "semsource: unknown subcommand %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
		return nil
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Usage: semsource <command> [options]

Commands:
  init        Interactive setup wizard — creates semsource.json
  run         Start the ingestion engine
  add         Add a source to an existing config
  remove      Remove a source from the config
  sources     List configured sources
  validate    Check config without starting
  version     Print version and commit

Examples:
  semsource init --quick              Auto-detect and configure with defaults
  semsource add ast --path ./src --language go
  semsource add repo --url https://github.com/org/repo
  semsource remove                    Interactive source removal
  semsource remove --manifest <name>  Remove a runtime-added source while the service is stopped
  semsource sources                   Show what's configured
  semsource run --log-level debug     Start with verbose logging

Run 'semsource <command> -h' for command-specific options.
`)
}

// initCmd runs the interactive setup wizard.
func initCmd(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	configPath := fs.String("config", "semsource.json", "path to write config file")
	quick := fs.Bool("quick", false, "accept all auto-detected defaults with zero prompts")
	if err := fs.Parse(args); err != nil {
		return err
	}
	term := cli.NewTerm(os.Stdin, os.Stdout)
	if *quick {
		return cli.InitQuick(term, *configPath)
	}
	return cli.Init(term, *configPath)
}

// addCmd adds a source to an existing config.
func addCmd(args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	configPath := fs.String("config", "semsource.json", "path to semsource JSON config file")
	// --config comes before the source type. Parsing stops at the type, so
	// the type and its own flags reach Add untouched; a flag this set does
	// not know is an error, not a warning followed by a write (#267).
	if err := fs.Parse(args); err != nil {
		return err
	}
	term := cli.NewTerm(os.Stdin, os.Stdout)
	return cli.Add(term, *configPath, fs.Args())
}

// removeCmd removes a source from the config.
func removeCmd(args []string) error {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	configPath := fs.String("config", "semsource.json", "path to semsource JSON config file")
	index := fs.Int("index", -1, "source index to remove (1-based, from 'semsource sources')")
	manifest := fs.String("manifest", "", "instance to remove from the persisted desired manifest (service stopped; needs NATS)")
	natsURL := fs.String("nats-url", "", "NATS server URL for --manifest (overrides NATS_URL env and config)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *manifest != "" {
		return removeManifestCmd(context.Background(), *configPath, *natsURL, *manifest)
	}
	term := cli.NewTerm(os.Stdin, os.Stdout)
	// Convert from 1-based (user-facing) to 0-based (internal).
	idx := *index - 1
	return cli.Remove(term, *configPath, idx)
}

// sourcesCmd lists configured sources.
func sourcesCmd(args []string) error {
	fs := flag.NewFlagSet("sources", flag.ContinueOnError)
	configPath := fs.String("config", "semsource.json", "path to semsource JSON config file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	term := cli.NewTerm(os.Stdin, os.Stdout)
	return cli.Sources(term, *configPath)
}

// validateCmd checks the config without starting the engine.
func validateCmd(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	configPath := fs.String("config", "semsource.json", "path to semsource JSON config file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	term := cli.NewTerm(os.Stdin, os.Stdout)
	return cli.Validate(context.Background(), term, *configPath)
}

// buildLogger constructs an slog.Logger at the given level writing JSON to stdout.
func buildLogger(level string) *slog.Logger {
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}
