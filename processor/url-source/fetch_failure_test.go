package urlsource

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	urlhandler "github.com/c360studio/semsource/handler/url"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/seedsup"
)

const (
	pageA = "https://a.example.com/a"
	pageB = "https://b.example.com/b"
)

var errRefused = errors.New("connection refused")

// answer is what a held request gets: an error, or a response with this status
// and, for a redirect, this target.
type answer struct {
	err      error
	status   int
	location string
}

type heldPage struct {
	arrived chan struct{}
	answers chan answer
}

// gatedWeb holds every request until the test answers it. A page's next request
// starts only after the one before it was handled in full, so once await
// returns, everything that page's earlier fetches record is in place.
type gatedWeb map[string]heldPage

func newGatedWeb(pages ...string) gatedWeb {
	web := gatedWeb{}
	for _, page := range pages {
		web[page] = heldPage{arrived: make(chan struct{}), answers: make(chan answer)}
	}
	return web
}

func (w gatedWeb) RoundTrip(req *http.Request) (*http.Response, error) {
	page, ok := w[req.URL.String()]
	if !ok {
		return nil, errors.New("unexpected request")
	}
	select {
	case page.arrived <- struct{}{}:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	select {
	case a := <-page.answers:
		if a.err != nil {
			return nil, a.err
		}
		header := http.Header{}
		if a.location != "" {
			header.Set("Location", a.location)
		}
		return &http.Response{StatusCode: a.status, Header: header, Request: req,
			Body: io.NopCloser(strings.NewReader(""))}, nil
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
}

func (w gatedWeb) await(t *testing.T, page string) {
	t.Helper()
	select {
	case <-w[page].arrived:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s was not fetched", page)
	}
}

// poll answers the held request for page and waits for the next one.
func (w gatedWeb) poll(t *testing.T, page string, a answer) {
	t.Helper()
	w[page].answers <- a
	w.await(t, page)
}

// seedPages runs the real seed pass over pages, answered in order, and then
// starts the real poll loops. It returns with every page's first poll held.
func seedPages(t *testing.T, web gatedWeb, pages []string, answers ...answer) *Component {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	pub, err := entitypub.New(stopTransport{}, logger)
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "test"},
		config:    Config{URLs: pages, PollInterval: "1ms"},
		logger:    logger,
		publisher: pub,
		distinct:  entitypub.NewDistinctTracker(),
		handler:   urlhandler.NewWithClient(logger, &http.Client{Transport: web}),
	}
	done := make(chan error, 1)
	go func() { done <- c.ingestAll(context.Background()) }()
	for i, page := range pages {
		web.await(t, page)
		web[page].answers <- answers[i]
	}
	if err := <-done; err != nil {
		t.Fatalf("seed: %v", err)
	}
	c.pollAll(context.Background())
	t.Cleanup(func() { stopPolling(t, c) })
	for _, page := range pages {
		web.await(t, page)
	}
	return c
}

func stopPolling(t *testing.T, c *Component) {
	t.Helper()
	for _, cancel := range c.cancelFuncs {
		cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.workers.Wait(ctx); err != nil {
		t.Errorf("join poll workers: %v", err)
	}
}

// assertFailure checks the count and last_error of the source's status report;
// an empty message means no last_error.
func assertFailure(t *testing.T, c *Component, step string, count int64, message string) {
	t.Helper()
	report := c.buildStatusReport("watching")
	if report.ErrorCount != count || int64(c.Health().ErrorCount) != count {
		t.Errorf("%s: error_count = %d, health %d, want %d", step, report.ErrorCount, c.Health().ErrorCount, count)
	}
	got := seedsup.Error{}
	if report.LastError != nil {
		got = *report.LastError
	}
	code := ""
	if message != "" {
		code = "WATCH_FAILED"
	}
	if got.Code != code || got.Message != message || got.Timestamp.IsZero() != (message == "") {
		t.Errorf("%s: last_error = %+v, want code %q message %q", step, got, code, message)
	}
}

// spec: ingestion-readiness / A url source reports that none of its pages can be fetched
func TestFetchFailure_OnlyPageIsReportedUntilAFetchSucceeds(t *testing.T) {
	web := newGatedWeb(pageA)
	c := seedPages(t, web, []string{pageA}, answer{err: errRefused})
	const unreachable = "a.example.com: the page could not be fetched"
	assertFailure(t, c, "after the seed", 1, unreachable)
	web.poll(t, pageA, answer{err: errRefused})
	assertFailure(t, c, "after a second failure", 1, unreachable)
	web.poll(t, pageA, answer{status: http.StatusOK})
	assertFailure(t, c, "after a good poll", 0, "")
	web.poll(t, pageA, answer{status: http.StatusServiceUnavailable})
	assertFailure(t, c, "after a later failed poll", 1, "a.example.com: HTTP 503")
	web.poll(t, pageA, answer{status: http.StatusNotModified})
	assertFailure(t, c, "after a 304", 0, "")
}

// spec: ingestion-readiness / A url source reports that none of its pages can be fetched
func TestFetchFailure_OneDeadPageIsOnlyCounted(t *testing.T) {
	web := newGatedWeb(pageA, pageB)
	c := seedPages(t, web, []string{pageA, pageB}, answer{status: http.StatusOK}, answer{status: http.StatusNotFound})
	assertFailure(t, c, "one page dead", 1, "")
	web.poll(t, pageA, answer{err: errRefused})
	assertFailure(t, c, "both pages failing", 2, "a.example.com: the page could not be fetched")
	web.poll(t, pageB, answer{status: http.StatusNotFound})
	assertFailure(t, c, "the latest failure is the other page's", 2, "b.example.com: HTTP 404")
	web.poll(t, pageA, answer{status: http.StatusOK})
	assertFailure(t, c, "one page back", 1, "")
}

// spec: ingestion-readiness / A url source reports that none of its pages can be fetched
func TestFetchFailure_StopIsNotAFailure(t *testing.T) {
	web := newGatedWeb(pageA)
	c := seedPages(t, web, []string{pageA}, answer{status: http.StatusOK})
	stopPolling(t, c) // ends the held poll
	assertFailure(t, c, "after the stop", 0, "")
}

// spec: ingestion-readiness / A url source reports that none of its pages can be fetched
func TestFetchFailure_StatusCarriesNoCredential(t *testing.T) {
	const page = "https://reader:hunter2@docs.example.com/p?sig=s3cr3t"
	const target = "https://cdn.example.net/p?token=t0k3n"
	web := newGatedWeb(page, target)
	c := seedPages(t, web, []string{page}, answer{err: errors.New("dial " + page)})
	check := func(step string) {
		t.Helper()
		assertFailure(t, c, step, 1, "docs.example.com: the page could not be fetched")
		raw, err := json.Marshal(c.buildStatusReport("watching"))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"reader", "hunter2", "s3cr3t", "t0k3n"} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("%s: status carries %q: %s", step, secret, raw)
			}
		}
	}
	check("direct failure")
	web[page].answers <- answer{status: http.StatusFound, location: target}
	web.await(t, target)
	web[target].answers <- answer{err: errRefused}
	web.await(t, page)
	check("failure after a redirect")
}
