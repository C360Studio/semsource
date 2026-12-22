# Java cross-repository calls: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests, each Java fixture compiled with javac 21 (local `eclipse-temurin:21-jdk` image) and exact edge sets

- [ ] 1.1 `source/ast/java`: two parser roots, B's view built from a walk, A parsed with B's lookup; every row of
  design § Sibling shapes, and each case the judge's ruling names: `lib.Base` with a member `Client` (javac binds
  `lib.Base.Client.send()`), `<Client extends Sender>`, a local class, `import static api.Outer.Client;`; the
  record `Key` beside an explicit constructor of distinct arity; `Log extends ArrayList<String>`; B alone and
  beside C, B declaring the name twice, an unrelated unadmitted method; two sibling blocks, same and different
  types. Premise: `calls.go:638,702,739,813,896,1797,2190,2251`, `imports.go:23`.
- [ ] 1.2 In-repo regression: the 7 edges and 46 markers the stricter binding removes on osh-core and osh-addons
  are each read against source; none is replaced by a wrong edge.
- [ ] 1.3 `processor/ast-source` registry: Go and Java views per path; per-language arrival and read marks; a first
  Java view wakes only frozen readers with a Java parser; withdrawing one view keeps the other, a vanished `go.mod`
  included; `close` removes both and bars a late install; a refused pass keeps the previous Java view; a `.java`
  watch parse reads the registry. Existing Go registry tests pass unchanged. Premise: `peers.go:40,53,76,164,214,238`,
  `component.go:1176,1241`.
- [ ] 1.4 Two-path component tests: B first; a Java-only frozen A before B, asserting the republished edge; a mixed
  B adding its Java view after its Go view; the Go guard unchanged on a mixed frozen A; B stopped and A's next sweep;
  a frozen A keeps its snapshot after B stops. Premise: `relink.go:104,120`, `golang/inputs.go:43,75`.

## 2. Code

- [ ] 2.1 `source/ast/java/peers.go` (view, parse-time `passDecls`, `BuildView`, unread-ancestor mark); `entities.go`
  `JavaDecls`; `calls.go` (one call path for receivers, static calls and constructors; D3 at `bareClass` and
  `bindWritten`; `oneType` on proof); `imports.go` (static import kind).
- [ ] 2.2 `processor/ast-source/peers.go`, `component.go` and `relink.go`: D2.

## 3. Verification

- [ ] 3.1 Repeat the trial: osh-core `235c0ea` as peer, osh-addons `2924423` (`services`, `processing`,
  `persistence`, `comm`) as caller; every gain, loss and retarget classified, a sample of gains read against source,
  in-repo edges of both against `origin/main`, parse time both ways.
- [ ] 3.2 `ateam mutate` on the changed Java and registry code; `task lint` exit code; `task verify`;
  `go test -race ./processor/ast-source/ ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 Archive this change after the approving review record.
