import { test, expect } from "@playwright/test";

const pollTimeoutMs = Number(process.env.UI_PROFILE_TIMEOUT_MS || 240_000);
const pollIntervalMs = Number(process.env.UI_PROFILE_POLL_MS || 1_000);
const seededReadTimeoutMs = 60_000;

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function bodySnippet(body) {
  return body.replace(/\s+/g, " ").trim().slice(0, 500);
}

function contentType(response) {
  return response.headers()["content-type"] || "";
}

async function expectBackendResponse(response, label) {
  const body = await response.text();
  expect(
    contentType(response),
    `${label} fell through to HTML: ${bodySnippet(body)}`,
  ).not.toContain("text/html");
  return body;
}

async function pollCapabilities(request) {
  const deadline = Date.now() + pollTimeoutMs;
  let last = { status: "none", body: "no response" };
  while (Date.now() < deadline) {
    try {
      const response = await request.get("/source-manifest/capabilities", {
        failOnStatusCode: false,
      });
      const body = await response.text();
      last = { status: response.status(), body: bodySnippet(body) };
      const json = JSON.parse(body);
      if (
        response.ok() &&
        json.product?.key === "semsource" &&
        json.readiness?.source?.state === "ready" &&
        json.queries?.source_inventory?.availability === "ready" &&
        json.queries?.code_search?.availability === "ready" &&
        json.queries?.agent_tools?.availability === "ready" &&
        json.queries?.graph_projection?.availability === "ready" &&
        json.contracts?.fusion_graph_projection === "1"
      ) {
        return json;
      }
    } catch (error) {
      last = {
        status: "request-error",
        body: error instanceof Error ? error.message : String(error),
      };
    }
    await sleep(pollIntervalMs);
  }
  throw new Error(
    `capabilities did not become source/search ready within ${pollTimeoutMs}ms; ` +
      `last response: HTTP ${last.status} ${last.body}`,
  );
}

async function assertAdvertisedGetRoutes(request, capabilities) {
  const routes = Object.values(capabilities.queries).filter(
    (capability) =>
      capability.availability === "ready" && capability.method === "GET",
  );
  expect(routes.length).toBeGreaterThanOrEqual(4);
  for (const capability of routes) {
    expect(capability.href).toMatch(/^\/[a-z0-9/_-]+$/);
    const response = await request.get(capability.href, {
      failOnStatusCode: false,
    });
    const body = await expectBackendResponse(
      response,
      `advertised GET ${capability.href}`,
    );
    expect(response.ok(), bodySnippet(body)).toBe(true);
  }
}

async function postGraphQL(request, label, query, variables) {
  const response = await request.post("/graphql", {
    data: variables ? { query, variables } : { query },
    failOnStatusCode: false,
  });
  const body = await expectBackendResponse(response, `graphql ${label}`);
  expect(
    response.ok(),
    `graphql ${label} HTTP ${response.status()}: ${bodySnippet(body)}`,
  ).toBe(true);
  const parsed = JSON.parse(body);
  expect(
    parsed.errors,
    `graphql ${label} returned errors: ${bodySnippet(body)}`,
  ).toBeUndefined();
  expect(parsed.data, `graphql ${label} missing data: ${bodySnippet(body)}`).toBeTruthy();
  return parsed.data;
}

function expectTriple(triples, predicate, expectedObject) {
  expect(Array.isArray(triples)).toBe(true);
  const match = triples.find(
    (triple) =>
      triple?.predicate === predicate &&
      (expectedObject === undefined || String(triple?.object) === String(expectedObject)),
  );
  expect(
    match,
    `missing triple (${predicate}${expectedObject !== undefined ? ` = ${expectedObject}` : ""}) in ${JSON.stringify(triples)}`,
  ).toBeTruthy();
}

// Exercises the live GraphQL query operations served by graph-gateway
// (semsource#251 / semengine#567):
//   - entitiesByPredicate(predicate[, value])
//   - entity(id)
//   - entitiesByPrefix(prefix)
//   - pathSearch(start, depth, direction[, predicates])
async function assertGraphQLSeededOperations(request, projectKey) {
  const alphaSuffix =
    ".workspace.golang.function.src-workbench_fixture-go-UiProfileFixtureAlpha";

  // 1a. entitiesByPredicate(predicate, value) — returns { entities: [String] }.
  // Discover the minted authority (<org>.<platform>) from the alpha entity ID.
  const byTitleData = await postGraphQL(
    request,
    "entitiesByPredicate(predicate, value)",
    `query($predicate: String!, $value: String!) {
      entitiesByPredicate(predicate: $predicate, value: $value) {
        entities
      }
    }`,
    {
      predicate: "dc.terms.title",
      value: "UiProfileFixtureAlpha",
    },
  );
  const titleMatches = byTitleData.entitiesByPredicate?.entities;
  expect(Array.isArray(titleMatches)).toBe(true);
  const alphaCandidates = titleMatches.filter(
    (id) =>
      typeof id === "string" &&
      id.startsWith(`${projectKey}.`) &&
      id.endsWith(alphaSuffix),
  );
  expect(alphaCandidates).toHaveLength(1);
  const alphaID = alphaCandidates[0];
  const authority = alphaID.slice(0, alphaID.length - alphaSuffix.length);
  const betaID = `${authority}.workspace.golang.function.src-workbench_fixture-go-UiProfileFixtureBeta`;
  const fileID = `${authority}.workspace.golang.file.src-workbench_fixture-go`;

  // 1b. entitiesByPredicate(predicate) without value filter
  const byTypeData = await postGraphQL(
    request,
    "entitiesByPredicate(predicate)",
    `query($predicate: String!) {
      entitiesByPredicate(predicate: $predicate) {
        entities
      }
    }`,
    {
      predicate: "code.artifact.type",
    },
  );
  expect(byTypeData.entitiesByPredicate?.entities).toEqual(
    expect.arrayContaining([alphaID, betaID, fileID]),
  );

  // 2. entity(id) — pins ExactEntity { entity { id triples } kvRevision }
  const entityData = await postGraphQL(
    request,
    "entity(id)",
    `query($id: String!) {
      entity(id: $id) {
        entity {
          id
          triples { predicate object }
        }
        kvRevision
      }
    }`,
    { id: alphaID },
  );
  expect(entityData.entity?.kvRevision).toEqual(expect.any(Number));
  const alphaEntity = entityData.entity?.entity;
  expect(alphaEntity?.id).toBe(alphaID);
  expectTriple(alphaEntity?.triples, "dc.terms.title", "UiProfileFixtureAlpha");
  expectTriple(alphaEntity?.triples, "code.artifact.type", "function");
  expectTriple(
    alphaEntity?.triples,
    "code.artifact.path",
    "src/workbench_fixture.go",
  );
  expectTriple(alphaEntity?.triples, "code.structure.belongs", fileID);

  // 3. entitiesByPrefix(prefix) — pins EntityPage { entities { id triples } next_cursor }
  const prefix = `${authority}.workspace.golang.function`;
  const prefixData = await postGraphQL(
    request,
    "entitiesByPrefix(prefix)",
    `query($prefix: String!) {
      entitiesByPrefix(prefix: $prefix) {
        entities {
          id
          triples { predicate object }
        }
        next_cursor
      }
    }`,
    { prefix },
  );
  expect(Array.isArray(prefixData.entitiesByPrefix)).toBe(false);
  const prefixEntities = prefixData.entitiesByPrefix?.entities;
  expect(Array.isArray(prefixEntities)).toBe(true);
  const byId = new Map(prefixEntities.map((entity) => [entity.id, entity]));
  expect(byId.has(alphaID)).toBe(true);
  expect(byId.has(betaID)).toBe(true);
  expectTriple(
    byId.get(betaID)?.triples,
    "dc.terms.title",
    "UiProfileFixtureBeta",
  );
  expectTriple(byId.get(betaID)?.triples, "code.relationship.calls", alphaID);

  // 4. pathSearch(startEntity, maxDepth, direction[, predicates])
  // Routes to graph.query.pathSearch and returns PathSearchResult { entities, paths }.
  const pathSearchUnfiltered = await postGraphQL(
    request,
    "pathSearch(startEntity, maxDepth, direction)",
    `query($startEntity: String!, $maxDepth: Int!, $direction: String!) {
      pathSearch(startEntity: $startEntity, maxDepth: $maxDepth, direction: $direction) {
        entities { id }
        paths { from predicate to }
      }
    }`,
    {
      startEntity: betaID,
      maxDepth: 1,
      direction: "OUTGOING",
    },
  );
  const unfilteredIds = (pathSearchUnfiltered.pathSearch?.entities || []).map(
    (entity) => entity.id,
  );
  expect(unfilteredIds).toEqual(
    expect.arrayContaining([betaID, alphaID, fileID]),
  );

  const pathSearchCallsOnly = await postGraphQL(
    request,
    "pathSearch(startEntity, maxDepth, direction, predicates)",
    `query($startEntity: String!, $maxDepth: Int!, $direction: String!, $predicates: [String]) {
      pathSearch(startEntity: $startEntity, maxDepth: $maxDepth, direction: $direction, predicates: $predicates) {
        entities { id }
        paths { from predicate to }
      }
    }`,
    {
      startEntity: betaID,
      maxDepth: 1,
      direction: "OUTGOING",
      predicates: ["code.relationship.calls"],
    },
  );
  const callsOnlyIds = (pathSearchCallsOnly.pathSearch?.entities || []).map(
    (entity) => entity.id,
  );
  expect(callsOnlyIds).toEqual(expect.arrayContaining([betaID, alphaID]));
  expect(callsOnlyIds).not.toContain(fileID);
  const flatSteps = (pathSearchCallsOnly.pathSearch?.paths || []).flat();
  expect(flatSteps).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        from: betaID,
        predicate: "code.relationship.calls",
        to: alphaID,
      }),
    ]),
  );
}

async function assertProxyAllowlist(request, projectKey) {
  const health = await request.get("/health", { failOnStatusCode: false });
  const healthBody = await expectBackendResponse(health, "health");
  expect(health.ok(), bodySnippet(healthBody)).toBe(true);
  expect(JSON.parse(healthBody)).toMatchObject({
    component: "semsource",
    healthy: true,
  });

  // The capabilities gate is not a barrier for these reads: source-ready can be
  // sent before the publisher drains, and the index-ready envelope can be stale
  // and read ready for an empty graph (#285). Retry until the whole seeded
  // condition holds.
  await expect(async () => {
    await assertGraphQLSeededOperations(request, projectKey);
  }).toPass({ timeout: seededReadTimeoutMs, intervals: [pollIntervalMs] });

  const metrics = await request.get("/metrics", { failOnStatusCode: false });
  const metricsBody = await expectBackendResponse(metrics, "metrics");
  expect(metrics.ok(), bodySnippet(metricsBody)).toBe(true);

  for (const [path, data] of [
    ["/code-context/context", {}],
    ["/code-context/impact", {}],
    ["/doc-context/context", {}],
  ]) {
    const response = await request.post(path, {
      data,
      failOnStatusCode: false,
    });
    const body = await expectBackendResponse(response, path);
    expect(response.status(), bodySnippet(body)).not.toBe(404);
    expect(response.status(), bodySnippet(body)).toBeLessThan(500);
  }

  const mcp = await request.post("/mcp-gateway/mcp", {
    headers: { Accept: "application/json, text/event-stream" },
    data: {},
    failOnStatusCode: false,
  });
  await expectBackendResponse(mcp, "mcp");
  expect(mcp.status()).not.toBe(404);
  expect(mcp.status()).toBeLessThan(500);
}

async function assertGraphWebSocket(page) {
  const outcome = await page.evaluate(
    ({ timeoutMs }) =>
      new Promise((resolve, reject) => {
        let opened = false;
        const scheme = window.location.protocol === "https:" ? "wss:" : "ws:";
        const url = `${scheme}//${window.location.host}/ws`;
        const socket = new WebSocket(url);
        const timer = window.setTimeout(() => {
          socket.close();
          reject(
            new Error(`WebSocket did not open and close within ${timeoutMs}ms`),
          );
        }, timeoutMs);

        socket.addEventListener(
          "open",
          () => {
            opened = true;
            socket.close(1000, "ui profile smoke complete");
          },
          { once: true },
        );
        socket.addEventListener(
          "error",
          () => {
            window.clearTimeout(timer);
            reject(new Error("WebSocket upgrade failed before an open event"));
          },
          { once: true },
        );
        socket.addEventListener(
          "close",
          (event) => {
            window.clearTimeout(timer);
            if (!opened) {
              reject(
                new Error(
                  `WebSocket closed before opening (code ${event.code})`,
                ),
              );
              return;
            }
            resolve({ opened, url });
          },
          { once: true },
        );
      }),
    { timeoutMs: 10_000 },
  );

  // The browser emits `open` only after the server accepts the HTTP Upgrade
  // handshake (101 Switching Protocols). Reaching `close` proves cleanup too.
  expect(outcome).toEqual({
    opened: true,
    url: expect.stringMatching(/^ws(s)?:\/\/[^/]+\/ws$/),
  });
}

// spec: ui-profile / Same-origin SemSource routes for the UI profile
// spec: ui-profile / Light Playwright UI-profile smoke
test("advertised API routes stay behind the Caddy allowlist", async ({
  page,
  request,
}) => {
  const capabilities = await pollCapabilities(request);
  expect(capabilities).toMatchObject({
    contract_version: 1,
    product: { key: "semsource", name: "SemSource" },
    readiness: {
      source: { available: true, ready: true, state: "ready" },
    },
  });
  await assertAdvertisedGetRoutes(request, capabilities);
  await assertProxyAllowlist(request, capabilities.project.key);
  const response = await page.goto("/", { waitUntil: "domcontentloaded" });
  expect(response?.ok()).toBe(true);
  if (process.env.UI_PROFILE_FORCE_FAILURE === "1") {
    expect(
      false,
      "controlled UI profile failure requested for artifact validation",
    ).toBe(true);
  }
  await assertGraphWebSocket(page);
});

// spec: ui-profile / Same-origin SemSource routes for the UI profile
// spec: ui-profile / Light Playwright UI-profile smoke
test("retired and unknown routes return terminal JSON 404", async ({
  request,
}) => {
  for (const path of [
    "/semsource/health",
    "/flowbuilder/flows",
    "/trajectory/runs",
    "/api/status",
    "/okf/export",
    "/project-view/summary",
    // Retired raw-stream path: the contract moved to /ws when semstreams
    // beta.160 pinned the websocket output's serving path (#147). A clean
    // break, so the old path must 404 — never resurrect as an SPA fallback.
    "/graph",
    "/definitely-not-a-route",
  ]) {
    const response = await request.get(path, { failOnStatusCode: false });
    expect(response.status(), path).toBe(404);
    expect(contentType(response), path).toContain("application/json");
    expect(await response.json()).toEqual({ error: "not_found" });
  }
});

// spec: ui-profile / Light Playwright UI-profile smoke
test("workbench exposes real search evidence and keyboard detail", async ({
  page,
  request,
}) => {
  const capabilities = await pollCapabilities(request);
  const graphCapability = capabilities.queries.graph_projection;
  expect(graphCapability).toMatchObject({
    availability: "ready",
    method: "POST",
    href: "/code-context/context",
  });
  const response = await page.goto("/", { waitUntil: "domcontentloaded" });
  expect(response?.ok()).toBe(true);

  await expect(
    page.getByRole("heading", { level: 1, name: "SemSource" }),
  ).toBeVisible();
  await expect(
    page.getByRole("status", { name: /overall readiness/i }),
  ).toContainText(/ready/i);
  await expect(
    page.getByRole("heading", { level: 2, name: "Sources" }),
  ).toBeVisible();
  await expect(
    page.getByText(capabilities.project.key, { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("/workspace", { exact: true }).first(),
  ).toBeVisible();

  const tool = page.getByLabel("Tool", { exact: true });
  const query = page.locator("#argument-query");
  const graphInput = page.getByLabel(/graph query/i);
  const graphButton = page.getByRole("button", { name: /investigate graph/i });
  expect(await page.evaluate(() => document.activeElement?.tagName)).toBe(
    "BODY",
  );
  await page.keyboard.press("Tab");
  await expect(graphInput).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(graphButton).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(tool).toBeFocused();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Tab");
  await expect(query).toBeFocused();
  await page.keyboard.type("UiProfileFixtureAlpha");
  await page.keyboard.press("Enter");

  const reply = page.getByRole("article", { name: "Tool reply" });
  await expect(reply).toBeVisible({ timeout: pollTimeoutMs });
  await expect(reply).toContainText(/provenance/i);
  await expect(reply).toContainText(/workbench_fixture\.go/i);

  const graphQuery = "UiProfileFixtureAlpha";
  const graphResponsePromise = page.waitForResponse((candidate) => {
    const request = candidate.request();
    return (
      new URL(candidate.url()).pathname === graphCapability.href &&
      request.method() === graphCapability.method &&
      request.postDataJSON()?.want?.includes("graph")
    );
  });
  await graphInput.fill(graphQuery);
  await graphButton.click();

  const graphResponse = await graphResponsePromise;
  const graphRequest = graphResponse.request();
  expect(new URL(graphRequest.url()).pathname).toBe(graphCapability.href);
  expect(graphRequest.method()).toBe(graphCapability.method);
  expect(graphRequest.headers()["content-type"]).toContain("application/json");
  expect(graphRequest.postDataJSON()).toEqual({
    query: graphQuery,
    want: ["graph"],
  });

  const graphBody = await expectBackendResponse(
    graphResponse,
    `advertised graph POST ${graphCapability.href}`,
  );
  expect(graphResponse.ok(), bodySnippet(graphBody)).toBe(true);
  expect(contentType(graphResponse)).toContain("application/json");
  const graphEnvelope = JSON.parse(graphBody);
  expect(graphEnvelope).toMatchObject({
    contract_version: "2",
    graph: {
      nodes: expect.any(Array),
      edges: expect.any(Array),
      truncated: expect.any(Boolean),
    },
  });
  expect(graphEnvelope.deferred).not.toBe(true);
  expect(graphEnvelope.graph.nodes.length).toBeGreaterThan(0);

  const graphNavigator = page.getByRole("list", { name: /graph entities/i });
  await expect(graphNavigator).toBeVisible({ timeout: pollTimeoutMs });
  expect(await graphNavigator.getByRole("button").count()).toBeGreaterThan(0);
  await expect(
    page.getByRole("region", { name: /selected entity details/i }),
  ).toContainText(/UiProfileFixtureAlpha/i);
});

// Calls one tool as an MCP client without the workbench does.
async function callToolDirectly(request, href, name, args) {
  const headers = { Accept: "application/json, text/event-stream" };
  const post = (data) =>
    request.post(href, { headers, data: { jsonrpc: "2.0", ...data } });
  const opened = await post({
    id: 1,
    method: "initialize",
    params: {
      protocolVersion: "2025-06-18",
      capabilities: {},
      clientInfo: { name: "ui-profile-smoke", version: "1" },
    },
  });
  headers["Mcp-Session-Id"] = opened.headers()["mcp-session-id"];
  await post({ method: "notifications/initialized" });
  const response = await post({
    id: 2,
    method: "tools/call",
    params: { name, arguments: args },
  });
  const body = await expectBackendResponse(response, `tools/call ${name}`);
  await request.delete(href, { headers });
  const data = body.split("\n").find((line) => line.startsWith("data: "));
  expect(data, bodySnippet(body)).toBeTruthy();
  return JSON.parse(data.slice("data: ".length)).result.content[0].text;
}

// One call per read tool through Caddy against the real backend: the page shows
// exactly the text another MCP client gets to the same call (#925).
// spec: source-workbench / The search panel runs the agent read tools
// spec: source-workbench / The capability document names the agent tool endpoint
test("workbench runs each agent read tool and shows the agent's own reply", async ({
  page,
  request,
}) => {
  const { queries } = await pollCapabilities(request);
  expect(queries.agent_tools).toEqual({
    availability: "ready",
    method: "POST",
    href: "/mcp-gateway/mcp",
  });
  await page.goto("/", { waitUntil: "domcontentloaded" });
  const symbol = "UiProfileFixtureAlpha";
  for (const [name, args, evidence] of [
    ["code_search", { query: symbol, limit: 5 }, "workbench_fixture.go"],
    ["code_context", { query: symbol }, "semsource workbench alpha"],
    ["doc_context", { query: "optional workbench readiness" }, "README.md"],
    ["code_impact", { query: symbol, limit: 1 }, "UiProfileFixtureBeta"],
    ["graph_search", { query: symbol }, symbol],
    // The fixture has no versions, so the tool says so in its own words.
    ["code_changes", { project: "fixture", from: "1", to: "2" }, ""],
  ]) {
    await page.getByLabel("Tool", { exact: true }).selectOption(name);
    for (const [argument, value] of Object.entries(args))
      await page.locator(`#argument-${argument}`).fill(String(value));
    for (const unused of ["repository", "limit", "offset"])
      if (!(unused in args) && (await page.locator(`#argument-${unused}`).count()))
        await page.locator(`#argument-${unused}`).fill("");
    await expect(async () => {
      await page.getByRole("button", { name: "Run tool" }).click();
      const reply = page.getByRole("article", { name: "Tool reply" });
      await expect(reply).toContainText(JSON.stringify(args));
      const shown = (await reply.locator("pre, .plain").last().textContent()) ?? "";
      expect(shown).toContain(evidence);
      expect(shown).toBe(
        await callToolDirectly(request, queries.agent_tools.href, name, args),
      );
    }, `${name}: the page and another MCP client get the same text`).toPass({
      timeout: seededReadTimeoutMs,
      intervals: [pollIntervalMs],
    });
  }
});

// A result of each kind opens through Caddy in the real graph view (#925).
// spec: source-workbench / A result opens in the graph view
test("workbench opens a code result and a passage in the graph view", async ({
  page,
  request,
}) => {
  await pollCapabilities(request);
  await page.goto("/", { waitUntil: "domcontentloaded" });
  for (const [name, query, segment] of [
    ["code_search", "UiProfileFixtureAlpha", ".golang.function."],
    ["doc_context", "optional workbench readiness", ".web.chunk."],
  ]) {
    await page.getByLabel("Tool", { exact: true }).selectOption(name);
    await page.locator("#argument-query").fill(query);
    await expect(async () => {
      await page.getByRole("button", { name: "Run tool" }).click();
      await expect(page.getByRole("article", { name: "Tool reply" })).toContainText(name);
      const answered = page.waitForResponse(
        (response) => /-context\/context$/.test(response.url()),
        { timeout: 10_000 },
      );
      await page.getByRole("button", { name: /^Open in graph/ }).first().click();
      const graphInput = page.getByLabel("Graph query");
      await expect(graphInput).toBeFocused();
      const id = await graphInput.inputValue();
      expect(id).toContain(segment);
      // The real backend draws the opened entity alone, and it is selected.
      const { graph, nodes } = await (await answered).json();
      expect(graph.nodes.map(({ handle }) => handle)).toEqual([id]);
      await expect(
        page.getByRole("list", { name: "Graph entities" }).locator('[aria-pressed="true"]'),
      ).toContainText(nodes[0].name);
    }, `${name}: its first result opens as a graph`).toPass({
      timeout: seededReadTimeoutMs,
      intervals: [pollIntervalMs],
    });
  }
});
