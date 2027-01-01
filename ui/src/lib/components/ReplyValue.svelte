<script lang="ts">
  import { missingBodyText } from "$lib/contracts/caveats";
  import ReplyValue from "./ReplyValue.svelte";

  // Shows any JSON value whole: every field by its own name, in the reply's
  // order, as text. It knows no tool, so it cannot drop a field it has not seen.
  let { value, name }: { value: unknown; name?: string } = $props();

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
        <li><ReplyValue value={item} /></li>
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
          <dd><ReplyValue value={item} name={field} /></dd>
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
