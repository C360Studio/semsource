# An agent can ask what a project depends on

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:9bd5072b584c

Track: design (adds three Requirements to `graphrag-access`). No stored data, entity ID, setting or ingest behaviour
changes, so no reseed. Every existing tool call answers as before.

## Why

#958. We store which dependencies each Go module, npm package, Maven project and Gradle project declares, and no agent
tool shows them. Asked "what does this project depend on", the tools find the project and stop there. The owner approved
starting this from Backlog on 2027-01-01.

## What Changes

`graph_search` gets one optional argument, `dependencies_of`: a project's name, its manifest's path, or its full ID.
The reply lists indexed direct declarations. It reports output cuts and fails without a list on incomplete reads. For a small Gradle project (values illustrative):

```json
{"projects":[{"project":"sensorhub-datastore-h2","repository":"github-com-acme-osh-core","kind":"gradle",
  "declared_in":"persistence/sensorhub-datastore-h2/build.gradle","id":"<full ID>","total":2,"shown":2,"dependencies":[
  {"name":"com.h2database:h2-mvstore","version":"1.4.200","scope":"implementation"},
  {"name":"org.apache.lucene:lucene-analyzers-common","version":"8.11.2","scope":"embeddedApi"}]}],
 "projects_matched":1,"note":"Indexed declarations only. Ingest may be incomplete. Gradle: ..."}
```

Agents use this, including those of SemTeams and SemDragon. The workbench's search panel shows the new argument by
itself, because it builds its form from the server's list.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A new argument on the existing search tool, not a new tool (recommended).** An agent that wants dependencies names
  the project in its own field. Cost: about 400 bytes more in the tool list every session, and its size limit goes up by
  1 KB. Alternative: a tenth tool, which is clearer by name but costs about 700 bytes and another tool to choose from.
- **The project is named in that field, never guessed from a question (recommended).** "What depends on X" and "what
  does X depend on" hold the same words, and a guess could answer the wrong one. Alternative: detect it in the question.
- **Every project with that name is listed, each with its repository (recommended).** A name shared by two repositories
  gives two lists, up to 10 projects. Alternative: refuse and ask which one, which costs a second call.
- **Go's indirect dependencies are counted, not listed (recommended).** Our own `go.mod` has 21 direct and 75 indirect.
  The reply says how many it left out. Alternative: list them too, about four times the rows.
- **At most 100 dependencies in one reply (recommended).** Each list gives its total and how many are shown. The
  rest is in the named file. Alternative: pages, as `code_impact` has; worth adding when a real project is cut.
- **The reply says what our readers do not record (recommended).** A Gradle list leaves out other modules of the same
  build, version-catalog entries and what an applied script adds, so it never claims to be everything the build uses.
  Alternative: fix the readers first (#844 and #952 are separate issues).

## Non-goals

- What depends on a library (the reverse direction), transitive dependencies, and comparing versions.
- Looking up a standalone Gradle script or a Dockerfile, and suggesting similar names on a miss.
- Reading more from manifests. Turning a dependency into a link to another indexed repository.
- The failed lookup when `graph_search` is given one full ID: a separate bug, reported to the coordinator.

Gate files: none will be changed.
