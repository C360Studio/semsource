## 0. Approval

- [x] 0.1 Owner approved 2026-11-29 in the Enjoy conversation; the Approved-by line was entered at their instruction (#329 precedent).

## 1. supersession accept-and-queue

- [x] 1.1 Test first: a blocked pass still gets an `accepted` reply; an invalid or `source_removed` request gets an error and queues nothing; an identical pending request merges; a full queue is refused.
- [x] 1.2 Move the request checks into one function (D1); add the queue and worker (D2, D3) and `LifecycleRunResponse.Accepted` (D5).
- [x] 1.3 Test first: Stop during a blocked pass returns within its context, and the worker is joined (D4).

## 2. entitypub stop flush

- [x] 2.1 Test first: a stop flush against a publisher that never acks ends within half of Stop's remaining time, and the error names the undelivered count (D6).
- [x] 2.2 Bound the stop flush.

## 3. Callers and tests

- [x] 3.1 The four source callers treat `accepted` as success; ast keeps clearing its flag on an error reply.
- [x] 3.2 Move the governance integration tests that read reply counts to waiting on graph state (D5).

## 4. Verify

- [x] 4.1 `task verify`; `go test -race -count=1 -tags=integration ./processor/... ./internal/...`; `go test -tags=e2e ./test/e2e/`.
- [ ] 4.2 Post the image for the mini re-measure on #438 and #439 (#407).

Implementation note (D6): the stop bound cancels the publisher's run context at half of Stop's remaining time. That
ends the stop flush and also the batch the drain loop is still retrying, because when GRAPH refuses writes the loop
is almost always inside that batch's 90 s budget and never reaches the flush. The requirement's scenario holds
(`TestStopFlushLeavesHalfTheDeadline`).

Implementation note (D2): D2 merge narrowed to requests without an Absent set; see #449 for the objectstore-source
Absent semantics. An Absent set is the caller's state when it sent the request, so merging it into an earlier slot
could run it before a different Absent request sent in between (`TestIdenticalAbsentRequestsDoNotMerge`).
