#!/usr/bin/env sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
workflow="$project_dir/.github/workflows/ci.yml"
profile_smoke="$project_dir/scripts/ui-profile-smoke.sh"
task_action="$project_dir/.github/actions/setup-task/action.yml"

fail() {
	echo "UI publish workflow contract test failed: $*" >&2
	exit 1
}

require_text() {
	grep -F -- "$1" "$workflow" >/dev/null || fail "missing contract text: $1"
}

ruby -e 'require "yaml"; YAML.parse_file(ARGV.fetch(0))' "$workflow" ||
	fail "workflow is not valid YAML"

require_text "ui-quality:"
require_text "publish-ui:"
require_text "ui-release-smoke:"
require_text "publish-ui-build:"
require_text "needs: publish-ui"
require_text "packages: write"
require_text "packages: read"
require_text "github.event_name == 'push'"
require_text "ghcr.io/c360studio/semsource-ui"
require_text "./scripts/ui-image-metadata.sh"
require_text "platforms: linux/amd64,linux/arm64"
require_text "npx playwright install --with-deps chromium"
require_text "npm run test:a11y"
require_text "npm run test:e2e"
require_text 'SEMSOURCE_UI_VERSION: sha-${{ github.sha }}'
require_text 'SEMSOURCE_UI_VERSION=${{ steps.image.outputs.version }}'
require_text 'SEMSOURCE_UI_COMMIT=${{ github.sha }}'
require_text 'org.opencontainers.image.version=${{ steps.image.outputs.version }}'
require_text 'org.opencontainers.image.revision=${{ github.sha }}'

# The core image carries the v-prefixed tag like the UI image does; semver
# patterns other than {{version}} are dropped on prereleases (#402).
require_text "type=ref,event=tag"
# The latest tag must rank below type=sha (priority 100), or every main image
# carries the version label "latest" and two main builds look alike (#858).
require_text "type=raw,value=latest,enable={{is_default_branch}},priority=50"
require_text "type=sha,prefix="
if grep -F "pattern=v{{version}}" "$workflow" >/dev/null; then
	fail "type=semver,pattern=v{{version}} emits nothing on a prerelease; use type=ref,event=tag"
fi
require_text 'image: ${{ steps.image.outputs.repository }}'
require_text 'digest: ${{ steps.publish.outputs.digest }}'
require_text 'smoke_tag: ${{ steps.image.outputs.primary_tag }}'
require_text 'version: ${{ steps.image.outputs.version }}'
require_text 'revision: ${{ steps.image.outputs.revision }}'
require_text "./scripts/ui-release-image-verify.sh"
require_text '--output "$GITHUB_OUTPUT"'
require_text 'SEMSOURCE_UI_IMAGE: ${{ steps.verify.outputs.image_ref }}'
require_text "UI_PROFILE_PIN_EVIDENCE_FILE: release-evidence/semsource-ui-image.md"
require_text "run: task ui:smoke"
require_text '${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}'
require_text '${{ github.run_attempt }}'
require_text "actions/upload-artifact@v7"
require_text "Upload UI profile failure diagnostics"
require_text "if: failure()"
require_text 'semsource-ui-smoke-failure-${{ github.sha }}-attempt-${{ github.run_attempt }}'
require_text "path: test-results/ui-profile/**"
require_text "if-no-files-found: warn"

# The Task runner is installed through one local composite action, so the
# pinned version has a single home instead of a copy in every job that needs
# it. That indirection is the thing under test here: the workflow must reach
# Task only through it, and it must be the maintained upstream action.
[ -f "$task_action" ] ||
	fail "missing $task_action — the Task runner pin must have one home"
grep -F "go-task/setup-task@v2" "$task_action" >/dev/null ||
	fail "the setup-task composite action must use the maintained go-task/setup-task@v2"

if grep -F "uses: go-task/setup-task@v2" "$workflow" >/dev/null; then
	fail "workflow must install Task through ./.github/actions/setup-task, not by pinning it inline"
fi

# Exactly the jobs that run Task, and no others: lint (task lint), ui-quality
# (task ui:*), and ui-release-smoke (task ui:smoke). A new job that needs the
# runner should raise this count deliberately rather than by accident.
task_action_count=$(grep -Fc "uses: ./.github/actions/setup-task" "$workflow")
[ "$task_action_count" = "3" ] ||
	fail "workflow must install Task in exactly three jobs (lint, ui-quality, ui-release-smoke), found $task_action_count"

for file in "$workflow" "$task_action"; do
	if grep -F "arduino/setup-task" "$file" >/dev/null; then
		fail "$file must not use the obsolete arduino/setup-task action"
	fi
done

# Publishing waits on the aggregate that gates merges, the published core image
# is run on both architectures, and every job that can fail reaches the red-main
# alert (#469). test-media is outside Required on purpose (ROADMAP, "The v1 Gate").
ruby -e '
	require "yaml"
	jobs = YAML.safe_load(File.read(ARGV.fetch(0)), aliases: true).fetch("jobs")
	needs = ->(name) { Array(jobs.fetch(name)["needs"]) }
	gate = %w[test test-integration lint ui-quality e2e-local tier0-gate]
	missing = gate - needs.("required")
	abort "Required does not need #{missing.join(", ")}" unless missing.empty?
	%w[build-and-push publish-ui-build].each do |name|
		abort "#{name} must need required" unless needs.(name).include?("required")
		# A status function in if: would publish past a failed Required.
		abort "#{name} overrides the needs gate: #{jobs[name]["if"]}" if jobs[name]["if"].to_s =~ /always\(|failure\(|cancelled\(/
	end
	smoke = jobs.fetch("core-release-smoke")
	abort "core-release-smoke must need build-and-push" unless needs.("core-release-smoke").include?("build-and-push")
	legs = smoke.fetch("strategy").fetch("matrix").fetch("include").map { |l| [l["arch"], l["runner"]] }
	abort "core-release-smoke must run natively on both architectures: #{legs}" unless
		legs.sort == [["amd64", "ubuntu-latest"], ["arm64", "ubuntu-24.04-arm"]] && smoke["runs-on"] == "${{ matrix.runner }}"
	abort "core-release-smoke must run the published digest" unless
		smoke.dig("env", "IMAGE").to_s.end_with?("@${{ needs.build-and-push.outputs.digest }}")
	run = smoke.fetch("steps").find { |s| s["run"].to_s.include?("./scripts/core-profile-smoke.sh") }
	abort "core-release-smoke must smoke the published image" unless
		run && run.dig("env", "SEMSOURCE_SMOKE_IMAGE") == "${{ env.IMAGE }}"
	# The expected version comes from the checkout the image is built from, with
	# its tags; a later checkout can see a tag pushed meanwhile (#470).
	publish = jobs.fetch("build-and-push")
	checkout = publish.fetch("steps").find { |s| s["uses"].to_s.start_with?("actions/checkout@") }
	abort "build-and-push must check out full history" unless checkout.dig("with", "fetch-depth") == 0
	abort "core-release-smoke must expect the version line build-and-push computed" unless
		publish.dig("outputs", "version_line") == "${{ steps.identity.outputs.line }}" &&
		run.dig("env", "SEMSOURCE_SMOKE_VERSION_LINE") == "${{ needs.build-and-push.outputs.version_line }}"
	unwatched = jobs.keys - needs.("alert-red-main") - %w[alert-red-main test-media]
	abort "alert-red-main does not watch #{unwatched.join(", ")}" unless unwatched.empty?
' "$workflow" || fail "publish gate"

# On a pull request ui-quality runs its steps only when the UI or ci.yml changes
# (#924). The condition sits on the steps, so a skipped run still reports
# success to Required and a failed one still reports failure. The contract
# suites themselves run in lint, on every pull request.
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT
ruby -e '
	require "yaml"
	jobs = YAML.safe_load(File.read(ARGV.fetch(0)), aliases: true).fetch("jobs")
	job = jobs.fetch("ui-quality")
	draft_only = "github.event_name != \x27pull_request\x27 || !github.event.pull_request.draft"
	abort "ui-quality has a job-level condition, which Required would read as skipped: #{job["if"]}" unless job["if"] == draft_only
	checkout, scope, *checks = job.fetch("steps")
	abort "the diff needs the base commit" unless checkout.dig("with", "fetch-depth") == 2
	abort "the second step must decide the scope" unless scope["id"] == "scope" && !scope.key?("if")
	bad = checks.reject { |s| s["if"] == "steps.scope.outputs.run != \x27false\x27" }
	abort "steps without the scope condition: #{bad.map { |s| s["name"] || s["uses"] }}" unless bad.empty?
	abort "ui-quality runs no checks" if checks.empty?
	lint = jobs.fetch("lint").fetch("steps").find { |s| s["run"] == "task ui:image:release:test" }
	abort "lint must run the contract suites on every pull request" unless lint && !lint.key?("if")
	puts scope.fetch("run")
' "$workflow" >"$tmp_dir/scope.sh" || fail "ui-quality scope"

# Run the step's own script, as the runner does, on a merge commit whose second
# parent changes the given file.
scope_repo="$tmp_dir/repo"
scope_git() {
	git -C "$scope_repo" -c user.name=test -c user.email=test@example.invalid -c commit.gpgsign=false "$@"
}
expect_scope() { # event, changed file, want
	rm -rf "$scope_repo"
	git init -q "$scope_repo"
	mkdir -p "$scope_repo/ui/src"
	echo base >"$scope_repo/ui/src/moved.ts"
	scope_git add .
	scope_git commit -qm base
	base=$(scope_git rev-parse HEAD)
	scope_git checkout -q -b topic
	case "$2" in
	deleted) scope_git rm -q ui/src/moved.ts ;;
	no-parent) ;;
	*)
		mkdir -p "$scope_repo/$(dirname "$2")"
		echo change >"$scope_repo/$2"
		scope_git add .
		;;
	esac
	if [ "$2" != no-parent ]; then
		scope_git commit -qm change
		scope_git checkout -q "$base"
		scope_git merge -q --no-ff -m merge topic
	fi
	: >"$tmp_dir/output"
	(cd "$scope_repo" && GITHUB_EVENT_NAME=$1 GITHUB_OUTPUT="$tmp_dir/output" \
		bash -e "$tmp_dir/scope.sh") >"$tmp_dir/log" 2>&1 ||
		fail "the scope step failed for $1 $2: $(cat "$tmp_dir/log")"
	[ "$(cat "$tmp_dir/output")" = "run=$3" ] ||
		fail "ui-quality scope for $1 $2: got '$(cat "$tmp_dir/output")', want run=$3"
}
expect_scope pull_request ui/src/app.ts true
expect_scope pull_request ui/Dockerfile true
expect_scope pull_request test/ui/ui-profile.spec.mjs true
expect_scope pull_request .github/workflows/ci.yml true
expect_scope pull_request deleted true
expect_scope pull_request no-parent true
expect_scope pull_request handler/doc/splitter.go false
expect_scope pull_request docs/ui/notes.md false
expect_scope push handler/doc/splitter.go true

# Quickstart and Garage run outside ci.yml; the watchdog hears about them by
# workflow name, so a rename would silence it (#857).
ruby -e '
	require "yaml"
	watchdog, *watched = ARGV.map { |f| YAML.safe_load(File.read(f), aliases: true) }
	# YAML 1.1 reads the bare key on: as true.
	trigger = watchdog.fetch(true).fetch("workflow_run")
	names = watched.map { |w| w.fetch("name") }
	abort "watches #{trigger["workflows"]}, not #{names}" unless trigger["workflows"].sort == names.sort
	abort "must run on completed main runs: #{trigger}" unless trigger["types"] == ["completed"] && trigger["branches"] == ["main"]
' "$project_dir/.github/workflows/red-main-watchdog.yml" \
	"$project_dir/.github/workflows/quickstart.yml" \
	"$project_dir/.github/workflows/garage-compat.yml" || fail "red-main watchdog"

core_publish=$(awk '
  /^  build-and-push:/ { in_job = 1 }
  /^  publish-ui:/ { in_job = 0 }
  in_job { print }
' "$workflow")
if printf '%s\n' "$core_publish" | grep -F "setup-task" >/dev/null; then
	fail "core build-and-push must not install the unused Task runner"
fi

# Each platform builds natively and pushes by digest; publish-ui only merges
# them. No QEMU on the UI path: npm under arm64 emulation hit SIGILL and hung
# the job to its timeout (semsource#219).
ui_build=$(awk '
  /^  publish-ui-build:/ { in_job = 1 }
  /^  publish-ui:/ { in_job = 0 }
  in_job { print }
' "$workflow")
printf '%s\n' "$ui_build" | grep -F "docker/build-push-action@v7" >/dev/null ||
	fail "publish-ui-build does not build the image"
printf '%s\n' "$ui_build" | grep -F "runner: ubuntu-24.04-arm" >/dev/null ||
	fail "publish-ui-build does not build arm64 on a native arm runner"
printf '%s\n' "$ui_build" | grep -F "push-by-digest=true" >/dev/null ||
	fail "publish-ui-build does not push by digest"
printf '%s\n' "$ui_build" | grep -F "platforms: linux/\${{ matrix.arch }}" >/dev/null ||
	fail "publish-ui-build does not build one platform per runner"
printf '%s\n' "$ui_build" | grep -F "provenance: mode=max" >/dev/null ||
	fail "publish-ui-build dropped max provenance"
printf '%s\n' "$ui_build" | grep -F "sbom: true" >/dev/null ||
	fail "publish-ui-build dropped the SBOM"

ui_publish=$(awk '
  /^  publish-ui:/ { in_job = 1 }
  /^  ui-release-smoke:/ { in_job = 0 }
  in_job { print }
' "$workflow")
printf '%s\n' "$ui_publish" | grep -F "needs: publish-ui-build" >/dev/null ||
	fail "publish-ui does not wait for the platform builds"
printf '%s\n' "$ui_publish" | grep -F "./scripts/ui-image-merge.sh" >/dev/null ||
	fail "publish-ui does not merge the platform digests"
if printf '%s\n' "$ui_build$ui_publish" | grep -F "setup-qemu-action" >/dev/null; then
	fail "the UI publish path must not use QEMU emulation"
fi
if printf '%s\n' "$ui_publish" | grep -F "task ui:smoke" >/dev/null; then
	fail "publish-ui must stop after publishing"
fi
if printf '%s\n' "$ui_publish" | grep -F "ui-release-image-verify" >/dev/null; then
	fail "publish-ui must leave verification to ui-release-smoke"
fi

release_smoke=$(awk '
  /^  ui-release-smoke:/ { in_job = 1 }
  in_job { print }
' "$workflow")
printf '%s\n' "$release_smoke" | grep -F "ui-release-image-verify" >/dev/null ||
	fail "ui-release-smoke does not verify the registry image"
printf '%s\n' "$release_smoke" | grep -F "task ui:smoke" >/dev/null ||
	fail "ui-release-smoke does not run the released profile smoke"

grep -F "config --images" "$profile_smoke" >/dev/null ||
	fail "released smoke does not inspect the rendered Compose image pin"
grep -F "running_ui_image=" "$profile_smoke" >/dev/null ||
	fail "released smoke does not inspect the running UI container image pin"
grep -F "ui-profile-pin-verify.sh" "$profile_smoke" >/dev/null ||
	fail "released smoke does not independently verify observed profile pins"
grep -F "*:latest@sha256:*" "$profile_smoke" >/dev/null ||
	fail "released smoke does not reject digest-qualified latest"

# Package write permission must be job-scoped; PR-triggered jobs inherit only
# the top-level read permission and can neither log in nor publish.
top_permissions=$(awk '
  /^permissions:/ { in_permissions = 1; next }
  in_permissions && /^[^ ]/ { exit }
  in_permissions { print }
' "$workflow")
printf '%s\n' "$top_permissions" | grep -F "contents: read" >/dev/null ||
	fail "top-level contents permission is not read-only"
if printf '%s\n' "$top_permissions" | grep -F "packages: write" >/dev/null; then
	fail "package write permission must not be granted at workflow scope"
fi

echo "UI publish workflow contract tests passed"
