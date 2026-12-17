# Design: one source_roots list for both add routes

Drafted by claude (opus, medium) at `e0cd935`. Line numbers are from that commit.

## Context

- HTTP: `ingestHandlerConfig` hands `cfg.SourceRoots`, read from the file at each boot, to source-manifest's factory
  (`cmd/semsource/run.go:1126`); `processor/source-manifest/http_sources.go:73` enforces it.
- MCP: `mcpGatewayComponentConfig` writes the list into the component's config as `allowed_roots` (`run.go:742`). The
  config bucket retains it, and an equal file version does not replace it. `processor/mcp-gateway/tools.go:84` enforces
  the retained value.
- Reproduced by `TestIntegrationAddRoutesShareTheFilesSourceRoots`: two boots on one store, then both routes called over
  HTTP. MCP gives the old answer both when the list is narrowed and when it is widened. The drift warning names
  `components.mcp-gateway`, which the issue had left unconfirmed.
- Precedent: code-context and supersession already receive boot-time values through their `Register` call
  (`run.go:410`, `:412`).

## Goals / Non-Goals

Goals: one value, read once per boot, reaches both routes; nothing reports the list as unapplied when it is applied.
Non-goals: re-checking retained sources at boot and relative paths (#506); changes to `sourceallow.Enforce`.

## Decisions

### D1. Both routes read the file's list

- **(a) Hand the file's list to the gateway's factory at boot (recommended).** `mcpgateway.Register` takes the list, and
  the composition root passes the same value source-manifest gets. The list is operator policy, so the operator's file is
  its authority; a narrowed list applies at the next restart.
- (b) Both read the retained copy. They agree, but a narrowed list then silently stays open on both routes until
  `config_revision` moves.
- (c) Refuse to boot when the two differ. Safe, but turns a one-line edit into an outage and keeps two copies.

Adopter seam: an operator who edits `source_roots` and restarts is done. Doing nothing changes nothing.

#506 is not made harder: its boot check needs the file's list at the composition root, where this leaves the only copy.

### D2. Drop `allowed_roots` from the gateway's component config

- **(a) Remove the field and bump the composition generation to 10 (recommended).** The generated composition changes, so
  the fingerprint guard requires the bump. beta.18 is at 7 and `main` at 9, so a release upgrade pays one rewrite of the
  retained configuration either way.
- (b) Keep writing it and ignore it on read. No bump, but every unbumped edit then logs that the file's value was not
  applied when it was.

Adopter seam: nothing to do. `allowed_roots` was never a `semsource.json` setting.

## Risks / Trade-offs

- The first start at generation 10 drops sources that exist only in the retained configuration. Same rule as every
  generation bump, documented in the README.
- The gateway decodes its config leniently, so a leftover `allowed_roots` key would be ignored, not obeyed.

## Migration Plan

Upgrade in place, no reseed. After a rollback to an earlier version on the same store, MCP `add_source` refuses every path,
because the stored list is gone and an older generation never replaces a newer one, whatever `config_revision` says. It
fails closed, HTTP is unaffected, and going forward again or provisioning a fresh store restores it.

## Open Questions

None. D1 and D2 each have a recommended option above.
