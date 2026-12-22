# Java cross-repository calls: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests, each Java fixture compiled with javac 21 (local `eclipse-temurin:21-jdk` image) and exact edge sets

- [ ] 1.1 `source/ast/java`: two parser roots, B's view built from a walk, A parsed with B's lookup (design § Sibling
  shapes, every row): inherited interface method, overloads by arity and varargs, constructors, two claimants,
  same simple name in B and C, split package bare and imported, A declaring the canonical name, wildcard and static
  imports, `java.lang` spelling, a withheld receiver, implicit constructor, private method, a candidate not admitted.
  Premise: `calls.go:2190,2251`, `calls.go:638,739,896`.
- [ ] 1.2 `processor/ast-source`: the registry holds both views; a Java first view marks a frozen reader that missed
  it; a Go-only change leaves Java views alone and the reverse; `close` removes both; a refused pass keeps the old
  Java view; a `.java` watch parse resolves with the registry. Premise: `peers.go:40,76,164,214,238`,
  `component.go:1241,1285`. Existing Go registry tests pass unchanged.
- [ ] 1.3 Two-path component test: B indexed after A (swept and frozen), and B stopped.

## 2. Code

- [ ] 2.1 `source/ast/java/peers.go`: `View`, `PeerType`, `PeerLookup`, parse-time `passDecls`, `BuildView`;
  `source/ast/entities.go`: `JavaDecls`; `calls.go`: one `callOn` for both receiver paths and the constructor path,
  consulting the view only through D3's proved binding.
- [ ] 2.2 `processor/ast-source/peers.go`, `component.go`: D2.

## 3. Verification

- [ ] 3.1 Repeat the trial: osh-core `235c0ea` as peer, osh-addons `2924423` (`services`, `processing`,
  `persistence`, `comm`) as caller; every gain, loss and retarget classified, a sample of gains read against
  source, osh-core's own edges byte-identical, parse time both ways.
- [ ] 3.2 `ateam mutate` on `source/ast/java/peers.go` and the registry changes; `task lint` exit code;
  `task verify`; `go test -race ./processor/ast-source/ ./source/ast/java/`.
- [ ] 3.3 Follow-up issue for D5 (inherited peer parents) filed unplaced, naming the 206-file count.

## 4. Archive

- [ ] 4.1 Archive this change after the approving review record.
