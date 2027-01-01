<script lang="ts">
  import { untrack } from "svelte";
  import {
    AgentToolError,
    listReadTools,
    runReadTool,
    type ListTools,
    type ReadTool,
    type RunTool,
    type ToolDefinition,
    type ToolReply,
  } from "$lib/api/agentTools";
  import { isSameOriginRelativeHref } from "$lib/api/search";
  import type { Capability } from "$lib/contracts/capabilities";
  import { replyCaveats } from "$lib/contracts/caveats";
  import { toolArguments, toolFields } from "$lib/contracts/toolForm";
  import {
    routesInReply,
    type GraphRoute,
    type GraphRoutes,
  } from "$lib/contracts/entityRoute";
  import type { LaggingIndex } from "$lib/state/readiness";
  import AnswerCaveats from "./AnswerCaveats.svelte";
  import ReplyValue from "./ReplyValue.svelte";

  const defaultList: ListTools = (href, signal) =>
    listReadTools(globalThis.fetch, href, signal);
  const defaultRun: RunTool = (href, tool, args, signal) =>
    runReadTool(globalThis.fetch, href, tool, args, signal);

  let {
    capability,
    indexes = [],
    list = defaultList,
    run = defaultRun,
    routes = {},
    onOpen = () => undefined,
  }: {
    capability: Capability | undefined;
    indexes?: LaggingIndex[];
    list?: ListTools;
    run?: RunTool;
    /** The graph routes a result can open through. */
    routes?: GraphRoutes;
    onOpen?: (id: string) => void;
  } = $props();

  const OPENS: Record<GraphRoute, string> = {
    graph_projection: "Code results",
    doc_context: "Document and configuration results",
  };

  interface Problem {
    message: string;
    retryable: boolean;
  }
  interface Answer extends ToolReply {
    tool: ReadTool;
    args: string;
    /** The reply as JSON, or undefined when its text is not JSON. */
    json: unknown;
  }

  let tools = $state<ToolDefinition[] | null>(null);
  let listProblem = $state<Problem | null>(null);
  let toolName = $state<ReadTool>("code_search");
  // Kept by argument name, so a query survives a change of tool.
  let values = $state<Record<string, string>>({});
  let toolSelect = $state<HTMLSelectElement>();
  let answer = $state.raw<Answer | null>(null);
  let problem = $state<Problem | null>(null);
  let loading = $state(false);
  let elapsedSeconds = $state(0);
  let controller: AbortController | null = null;
  let elapsedTimer: ReturnType<typeof setInterval> | null = null;
  let listController: AbortController | null = null;

  const advertisedRouteValid = $derived(
    capability?.method === "POST" && isSameOriginRelativeHref(capability.href),
  );
  const usable = $derived(
    capability?.availability === "ready" && advertisedRouteValid,
  );
  const tool = $derived(tools?.find(({ name }) => name === toolName));
  const form = $derived.by(() => {
    try {
      return { fields: tool ? toolFields(tool.inputSchema) : [] };
    } catch (cause) {
      return { fields: [], problem: (cause as Error).message };
    }
  });
  const complete = $derived(
    form.fields.every(
      ({ name, required }) => !required || (values[name] ?? "").trim() !== "",
    ),
  );
  // Said once: a reply can hold thousands of results.
  const waiting = $derived(
    answer
      ? [...routesInReply(answer.json, answer.fullIds ?? {})].flatMap(
          (route) => {
            const reason = routes[route]?.waiting;
            return reason === undefined
              ? []
              : [
                  `${OPENS[route]} cannot be opened in the graph yet: ${reason}`,
                ];
          },
        )
      : [],
  );
  // Availability is left out: a check must not discard a reply.
  const routeKey = $derived(
    JSON.stringify([capability?.method, capability?.href]),
  );

  function describe(cause: unknown, fallback: string): Problem {
    return cause instanceof AgentToolError
      ? { message: cause.message, retryable: cause.retryable }
      : { message: fallback, retryable: false };
  }

  function cancelActive(): void {
    controller?.abort();
    controller = null;
    if (elapsedTimer !== null) clearInterval(elapsedTimer);
    elapsedTimer = null;
    loading = false;
  }

  async function loadTools(): Promise<void> {
    listController?.abort();
    listProblem = null;
    if (!usable || !capability?.href) return;
    const request = new AbortController();
    listController = request;
    try {
      const offered = await list(capability.href, request.signal);
      if (request.signal.aborted) return;
      tools = offered;
      if (offered.length > 0 && !offered.some(({ name }) => name === toolName))
        toolName = offered[0].name;
    } catch (cause) {
      if (request.signal.aborted) return;
      listProblem = describe(cause, "The tool list could not be loaded");
    }
  }

  $effect(() => {
    if (!routeKey) return;
    cancelActive();
    answer = null;
    problem = null;
    tools = null;
    return () => {
      cancelActive();
      listController?.abort();
    };
  });

  $effect(() => {
    if (routeKey && usable) void untrack(loadTools);
  });

  function parsed(text: string): unknown {
    try {
      return JSON.parse(text) as unknown;
    } catch {
      return undefined;
    }
  }

  async function submit(): Promise<void> {
    if (!usable || !capability?.href || !tool || !complete || form.problem)
      return;
    cancelActive();
    answer = null;
    problem = null;
    const name = tool.name;
    const args = toolArguments(form.fields, values);
    const request = new AbortController();
    controller = request;
    loading = true;
    elapsedSeconds = 0;
    elapsedTimer = setInterval(() => (elapsedSeconds += 1), 1000);
    try {
      const reply = await run(capability.href, name, args, request.signal);
      if (request.signal.aborted) return;
      answer = {
        ...reply,
        tool: name,
        args: JSON.stringify(args),
        json: parsed(reply.text),
      };
    } catch (cause) {
      if (request.signal.aborted) return;
      problem = describe(cause, "The tool could not be run");
    }
    cancelActive();
  }

  // A pending run or its retry belongs to the tool it was started with. A reply
  // stays: it names its own tool and arguments.
  function dropRun(): void {
    cancelActive();
    problem = null;
  }

  function cancelRun(): void {
    cancelActive();
    toolSelect?.focus();
  }
</script>

<section class="search-panel" aria-labelledby="agent-tools-heading">
  <div class="section-heading">
    <div>
      <p class="eyebrow">What an agent gets</p>
      <h2 id="agent-tools-heading">Search with the agent tools</h2>
    </div>
  </div>

  {#if !capability}
    <div class="truth-state" data-state="missing">
      <strong>Not advertised</strong>
      <p>This SemSource version has not advertised its agent tools.</p>
    </div>
  {:else if capability.availability === "unsupported"}
    <div class="truth-state" data-state="unsupported">
      <strong>Unsupported</strong>
      <p>
        {capability.reason?.message ?? "The agent tools are not supported."}
      </p>
    </div>
  {:else if !advertisedRouteValid}
    <div class="truth-state" data-state="invalid">
      <strong>Unavailable</strong>
      <p>
        Invalid agent tools contract: expected an advertised POST route on this
        origin.
      </p>
    </div>
  {:else}
    {#if capability.availability === "not_ready"}
      <div class="truth-state" data-state="not_ready">
        <strong>Not ready</strong>
        <p>{capability.reason?.message ?? "The agent tools are not ready."}</p>
      </div>
    {/if}
    {#if indexes.length > 0}
      <div class="truth-state" data-state="not_ready">
        <strong>Not every index is ready</strong>
        <p>An agent asking now gets the same reply as you do here.</p>
        <ul>
          {#each indexes as index (index.label)}
            <li>
              {index.label}: {index.state.replaceAll("_", " ")}{index.reason
                ? ` — ${index.reason}`
                : ""}
            </li>
          {/each}
        </ul>
      </div>
    {/if}

    {#if listProblem}
      <div class="truth-state error" role="alert">
        <strong>The tool list could not be loaded</strong>
        <p>{listProblem.message}</p>
        <button
          type="button"
          disabled={!usable}
          onclick={() => void loadTools()}>Retry tool list</button
        >
      </div>
    {:else if tools === null}
      <p class="idle" role="status">Loading the agent tools…</p>
    {:else if !tool}
      <div class="truth-state" data-state="missing">
        <strong>No read tools</strong>
        <p>SemSource's tool list holds none of the read tools.</p>
      </div>
    {:else}
      <form
        onsubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <div class="field">
          <label for="agent-tool">Tool</label>
          <select
            id="agent-tool"
            bind:this={toolSelect}
            bind:value={toolName}
            onchange={dropRun}
          >
            {#each tools as { name } (name)}
              <option value={name}>{name}</option>
            {/each}
          </select>
          <details>
            <summary>What agents are told about {tool.name}</summary>
            <p>{tool.description}</p>
          </details>
        </div>
        {#each form.fields as field (field.name)}
          <div class="field">
            <label for={`argument-${field.name}`}
              >{field.name}{field.required ? " (required)" : ""}</label
            >
            {#if field.kind === "boolean"}
              <select
                id={`argument-${field.name}`}
                aria-describedby={`help-${field.name}`}
                bind:value={
                  () => values[field.name] ?? "",
                  (value) => (values[field.name] = value)
                }
              >
                <option value="">not sent</option>
                <option value="true">true</option>
                <option value="false">false</option>
              </select>
            {:else}
              <input
                id={`argument-${field.name}`}
                aria-describedby={`help-${field.name}`}
                type="text"
                inputmode={field.kind === "integer" ? "numeric" : undefined}
                required={field.required}
                autocomplete="off"
                bind:value={
                  () => values[field.name] ?? "",
                  (value) => (values[field.name] = value)
                }
              />
            {/if}
            <p class="help" id={`help-${field.name}`}>{field.description}</p>
          </div>
        {/each}
        {#if form.problem}
          <p class="truth-state error" role="alert">{form.problem}</p>
        {/if}
        <button type="submit" disabled={!usable || Boolean(form.problem)}
          >Run tool</button
        >
      </form>
    {/if}

    <div class="search-state">
      <div aria-live="polite">
        {#if loading}
          <div class="active-search">
            <p class="idle" role="status">
              Running… {elapsedSeconds}
              {elapsedSeconds === 1 ? "second" : "seconds"} elapsed
            </p>
            <button type="button" onclick={cancelRun}>Cancel run</button>
          </div>
        {:else if problem}
          <div class="truth-state error" role="alert">
            <strong>The tool could not be run</strong>
            <p>{problem.message}</p>
            {#if problem.retryable}<button
                type="button"
                disabled={!usable}
                onclick={() => void submit()}>Retry run</button
              >{/if}
          </div>
        {:else if answer}
          <p class="result-note">
            Query results. Readiness checks do not refresh these results.
          </p>
          {#if answer.isError}
            <div class="truth-state error" role="alert">
              <strong>{answer.tool} returned an error</strong>
            </div>
          {/if}
          <AnswerCaveats
            title="Limits of this answer"
            caveats={replyCaveats(answer.json)}
          />
          {#each waiting as line (line)}<p class="idle">{line}</p>{/each}
        {:else}
          <p class="idle">
            Run a tool to see the reply an agent gets to the same call.
          </p>
        {/if}
      </div>

      {#if answer}
        <article aria-label="Tool reply">
          <h3>{answer.tool}</h3>
          <p class="arguments">Arguments sent: <code>{answer.args}</code></p>
          {#if answer.json === undefined}
            <p class="plain">{answer.text}</p>
          {:else}
            <ReplyValue
              value={answer.json}
              opener={{ fullIds: answer.fullIds ?? {}, routes, open: onOpen }}
            />
            <details>
              <summary>Exact reply text</summary>
              <pre data-testid="exact-reply">{answer.text}</pre>
            </details>
          {/if}
        </article>
      {/if}
    </div>
  {/if}
</section>

<style>
  .search-panel {
    margin-bottom: 1rem;
    padding: 1.35rem;
    border: 1px solid var(--border);
    border-radius: 1rem;
    background: rgb(16 28 47 / 92%);
  }

  .section-heading {
    margin-bottom: 1rem;
  }

  h2,
  h3,
  p {
    margin-top: 0;
  }

  h2 {
    margin-bottom: 0;
    font-size: 1.45rem;
  }

  h3 {
    margin-bottom: 0.4rem;
    font-size: 1rem;
  }

  .eyebrow {
    margin-bottom: 0.45rem;
    color: var(--accent);
    font-size: 0.72rem;
    font-weight: 700;
    letter-spacing: 0.13em;
    text-transform: uppercase;
  }

  form {
    display: grid;
    gap: 0.9rem;
    justify-items: start;
    margin-top: 1rem;
  }

  .field {
    width: 100%;
  }

  label {
    display: block;
    margin-bottom: 0.4rem;
    font-weight: 700;
  }

  .help,
  .arguments,
  .result-note,
  summary {
    color: var(--muted);
    font-size: 0.85rem;
  }

  .help {
    margin: 0.3rem 0 0;
  }

  summary {
    cursor: pointer;
  }

  details {
    margin-top: 0.6rem;
  }

  details p {
    margin: 0.5rem 0 0;
    color: var(--muted);
    font-size: 0.85rem;
  }

  input,
  select,
  button {
    border: 1px solid var(--border);
    border-radius: 0.65rem;
    color: var(--ink);
    font: inherit;
  }

  input,
  select {
    box-sizing: border-box;
    width: 100%;
    min-width: 0;
    padding: 0.75rem 0.85rem;
    background: #091424;
  }

  button {
    padding: 0.7rem 0.9rem;
    background: rgb(99 214 199 / 12%);
    cursor: pointer;
  }

  button:disabled {
    cursor: not-allowed;
    opacity: 0.7;
  }

  .search-state {
    margin-top: 1rem;
  }

  .active-search {
    display: flex;
    gap: 0.65rem;
    align-items: center;
  }

  .active-search .idle {
    flex: 1;
  }

  .truth-state,
  .idle {
    margin-bottom: 1rem;
    padding: 0.9rem 1rem;
    border-radius: 0.75rem;
    background: var(--surface-raised);
  }

  .idle {
    color: var(--muted);
    font-size: 0.84rem;
  }

  .truth-state p,
  .active-search .idle {
    margin-bottom: 0;
  }

  .truth-state ul {
    margin: 0.4rem 0 0;
    padding-left: 1.2rem;
  }

  .truth-state button {
    margin-top: 0.6rem;
  }

  .truth-state[data-state="not_ready"] {
    border: 1px solid color-mix(in srgb, var(--warning) 45%, var(--border));
  }

  .truth-state.error {
    border: 1px solid color-mix(in srgb, var(--danger) 55%, var(--border));
  }

  article {
    min-width: 0;
    padding: 1rem;
    border-radius: 0.75rem;
    background: #091424;
    font-size: 0.9rem;
  }

  .arguments,
  .plain,
  pre {
    overflow-wrap: anywhere;
  }

  .plain,
  pre {
    margin-bottom: 0;
    white-space: pre-wrap;
  }

  pre {
    padding: 0.85rem;
    border: 1px solid var(--border);
    border-radius: 0.6rem;
    background: #050b14;
  }
</style>
