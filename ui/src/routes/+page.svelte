<script lang="ts">
  import { onMount } from "svelte";
  import {
    keepLastGood,
    loadCapabilities,
    loadInventory,
    loadProjectSummary,
    type InventoryState,
    type ProjectSummaryState,
  } from "$lib/api/workbench";
  import { WorkbenchClientError } from "$lib/api/http";
  import { searchCode, type CodeSearch } from "$lib/api/search";
  import { createBootstrapController } from "$lib/state/bootstrap";
  import { createReadinessPoller } from "$lib/state/readinessPoller";
  import { isFullyReady } from "$lib/state/readiness";
  import WorkbenchShell from "$lib/components/WorkbenchShell.svelte";
  import type { WorkbenchCapabilities } from "$lib/contracts/capabilities";

  let capabilities = $state<WorkbenchCapabilities | null>(null);
  let inventory = $state<InventoryState | null>(null);
  let projectSummary = $state<ProjectSummaryState | null>(null);
  let loading = $state(true);
  let error = $state<{ message: string; kind: string } | null>(null);
  const search: CodeSearch = (href, query, errorContract, signal) =>
    searchCode(fetch, href, query, errorContract, signal);

  const bootstrap = createBootstrapController({
    loadCapabilities: (signal) => loadCapabilities(fetch, signal),
    loadInventory: (value, signal) => loadInventory(fetch, value, signal),
    loadProjectSummary: (value, signal) =>
      loadProjectSummary(fetch, value, signal),
    onStart: () => {
      inventory ??= { status: "loading" };
      projectSummary ??= { status: "loading" };
    },
    onCapabilities: (value) => {
      if (capabilities && capabilities.project.key !== value.project.key) {
        inventory = { status: "loading" };
        projectSummary = { status: "loading" };
      }
      capabilities = value;
      loading = false;
      error = null;
    },
    onInventory: (value) => (inventory = keepLastGood(inventory, value)),
    onProjectSummary: (value) =>
      (projectSummary = keepLastGood(projectSummary, value)),
    onError: (cause) => {
      const clientError = cause instanceof WorkbenchClientError ? cause : null;
      error = {
        message: clientError?.message ?? "Could not reach SemSource",
        kind: clientError?.kind ?? "disconnected",
      };
      loading = false;
    },
  });

  // A refresh leaves the page, and any error on it, alone until it succeeds.
  const refresh = () => void bootstrap.refresh();

  // Polls for as long as the page is open: fast while a readiness signal is
  // not ready or the last check failed, slower once everything is ready.
  const notReady = $derived(error !== null || !isFullyReady(capabilities));
  const poller = createReadinessPoller(refresh);
  $effect(() => {
    poller.sync(notReady);
  });

  onMount(() => {
    refresh();
    return () => {
      poller.stop();
      bootstrap.cancel();
    };
  });
</script>

<WorkbenchShell
  {capabilities}
  {inventory}
  {projectSummary}
  {loading}
  {error}
  onRetry={refresh}
  {search}
/>
