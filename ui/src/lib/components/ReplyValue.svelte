<script lang="ts">
  import { missingBodyText } from "$lib/contracts/caveats";
  import {
    fullEntityId,
    graphRoute,
    type EntityOpener,
  } from "$lib/contracts/entityRoute";
  import ReplyValue from "./ReplyValue.svelte";

  // Shows any JSON value whole: every field by its own name, in the reply's
  // order, as text. It knows no tool, so it cannot drop a field it has not seen.
  let {
    value,
    name,
    repository,
    opener,
  }: {
    value: unknown;
    name?: string;
    /** The repository beside this value, which its short ID needs. */
    repository?: unknown;
    opener?: EntityOpener;
  } = $props();

  const entity = $derived(
    opener && fullEntityId(name, value, repository, opener.fullIds),
  );
  // Two repositories can share a short ID, so its button names the repository.
  const openLabel = $derived(
    entity === value
      ? `Open in graph: ${entity}`
      : `Open in graph: ${String(value)} in ${String(repository)}`,
  );
  const route = $derived(
    entity ? opener?.routes[graphRoute(entity)!] : undefined,
  );

  const explanation = $derived(
    name === "body_reason" ? missingBodyText(value) : undefined,
  );
</script>

{#if Array.isArray(value)}
  {#if value.length === 0}
    <span class="empty">[]</span>
  {:else}
    <ol>
      {#each value as item, index (index)}
        <li><ReplyValue value={item} {opener} /></li>
      {/each}
    </ol>
  {/if}
{:else if typeof value === "object" && value !== null}
  {@const fields = Object.entries(value)}
  {#if fields.length === 0}
    <span class="empty">{"{}"}</span>
  {:else}
    <dl>
      {#each fields as [field, item] (field)}
        <div>
          <dt>{field}</dt>
          <dd>
            <ReplyValue
              value={item}
              name={field}
              repository={(value as Record<string, unknown>).repository}
              {opener}
            />
          </dd>
        </div>
      {/each}
    </dl>
  {/if}
{:else if typeof value === "string" && value.includes("\n")}
  <pre>{value}</pre>
{:else if value === ""}
  <span class="empty">""</span>
{:else}
  {String(value)}
{/if}
{#if entity && route}
  <button
    type="button"
    aria-label={openLabel}
    disabled={route.waiting !== undefined}
    onclick={() => opener?.open(entity)}>Open in graph</button
  >
{/if}
{#if explanation}<span class="explanation">{explanation}</span>{/if}

<style>
  dl,
  ol {
    display: grid;
    gap: 0.3rem;
    margin: 0;
  }

  ol {
    gap: 0.6rem;
    padding-left: 1.6rem;
  }

  ol > li::marker {
    color: var(--muted);
  }

  div {
    display: grid;
    grid-template-columns: minmax(6rem, max-content) minmax(0, 1fr);
    gap: 0.25rem 0.8rem;
  }

  dt,
  .empty,
  .explanation {
    color: var(--muted);
  }

  dd,
  li {
    min-width: 0;
    margin: 0;
    overflow-wrap: anywhere;
  }

  button {
    margin-left: 0.6rem;
    padding: 0.15rem 0.55rem;
    border: 1px solid var(--border);
    border-radius: 0.45rem;
    background: transparent;
    color: var(--accent);
    font: inherit;
    font-size: 0.8rem;
    cursor: pointer;
  }

  button:disabled {
    color: var(--muted);
    cursor: not-allowed;
  }

  pre {
    margin: 0;
    padding: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 0.6rem;
    background: #050b14;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .explanation::before {
    content: " — ";
  }

  @media (max-width: 700px) {
    div {
      grid-template-columns: minmax(0, 1fr);
    }

    ol {
      padding-left: 1.1rem;
    }
  }
</style>
