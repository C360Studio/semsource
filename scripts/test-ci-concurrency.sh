#!/usr/bin/env sh
# Contract: PR runs share one concurrency group per ref (a new push supersedes
# the old run), while push runs (main, tags) each get their own group. GitHub
# replaces a group's pending run when a third run arrives, whatever
# cancel-in-progress says, so a shared main group can drop a queued merge's CI.
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)

fail() {
	echo "CI concurrency contract test failed: $*" >&2
	exit 1
}

# shortcut: checks the group/cancel expressions textually per workflow instead of
# evaluating GitHub expressions; upgrade if the key's shape needs to vary.
for name in ci quickstart ui-smoke-dev garage-compat; do
	workflow="$project_dir/.github/workflows/$name.yml"
	ruby -e '
		require "yaml"
		c = YAML.safe_load(File.read(ARGV.fetch(0)), aliases: true).fetch("concurrency") { abort "no concurrency block" }
		g = c.fetch("group").to_s
		x = c.fetch("cancel-in-progress").to_s
		abort "group is not keyed per run for non-PR events: #{g}" unless g.include?("github.event_name == '"'"'pull_request'"'"' && github.ref || github.run_id")
		abort "cancel-in-progress is not limited to PR events: #{x}" unless x.include?("github.event_name == '"'"'pull_request'"'"'")
		abort "cancel-in-progress cancels the ready_for_review run: #{x}" unless x.include?("github.event.action != '"'"'ready_for_review'"'"'")
	' "$workflow" || fail "$name.yml"
done

echo "CI concurrency contract tests passed"
