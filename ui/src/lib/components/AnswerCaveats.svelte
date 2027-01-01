<script lang="ts">
  let { title, caveats }: { title: string; caveats: string[] } = $props();
</script>

{#if caveats.length > 0}
  <div class="caveats" role="note" aria-label={title}>
    <strong>{title}</strong>
    <ul>
      {#each caveats as caveat (caveat)}
        <li>{caveat}</li>
      {/each}
    </ul>
  </div>
{/if}

<style>
  .caveats {
    margin-bottom: 1rem;
    padding: 0.9rem 1rem;
    border: 1px solid color-mix(in srgb, var(--warning) 45%, var(--border));
    border-radius: 0.75rem;
    background: var(--surface-raised);
    overflow-wrap: anywhere;
  }

  ul {
    margin: 0.4rem 0 0;
    padding-left: 1.2rem;
  }
</style>
