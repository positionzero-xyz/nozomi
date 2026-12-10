package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const rssTmpl = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Test</title>%s</channel></rss>`

func rssItem(guid, title string) string {
	return `<item><guid>` + guid + `</guid><title>` + title + `</title>
<link>https://example.com/` + guid + `</link>
<description><![CDATA[<p>Hello &amp; <b>welcome</b></p>]]></description>
<pubDate>Tue, 08 Dec 2026 14:00:00 GMT</pubDate></item>`
}

// harness serves a mutable feed and records webhook posts.
type harness struct {
	mu       sync.Mutex
	items    []string // newest first, as feeds publish
	posts    []string // titles received by the webhook
	failHook bool
	feed     *httptest.Server
	hook     *httptest.Server
}

func newHarness(t *testing.T) *harness {
	h := &harness{}
	h.feed = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		io.WriteString(w, strings.Replace(rssTmpl, "%s", strings.Join(h.items, ""), 1))
	}))
	h.hook = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.failHook {
			http.Error(w, "nope", http.StatusTooManyRequests)
			return
		}
		var m teamsMessage
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &m); err != nil || len(m.Attachments) != 1 {
			t.Errorf("bad webhook payload: %s", b)
		}
		card := m.Attachments[0].Content.(map[string]any)
		title := card["body"].([]any)[0].(map[string]any)["text"].(string)
		h.posts = append(h.posts, title)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(h.feed.Close)
	t.Cleanup(h.hook.Close)
	return h
}

func (h *harness) courier(t *testing.T, stateFile string) *Nozomi {
	s, exists, err := LoadState(stateFile)
	if err != nil {
		t.Fatal(err)
	}
	return &Nozomi{
		Client: http.DefaultClient, FeedURL: h.feed.URL, Webhook: h.hook.URL, Render: DefaultRender,
		State: s, Seeded: exists, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestFirstRunSeedsThenDeliversOnlyNewInOrder(t *testing.T) {
	h := newHarness(t)
	stateFile := filepath.Join(t.TempDir(), "state.json")
	h.items = []string{rssItem("b", "Old B"), rssItem("a", "Old A")}

	n := h.courier(t, stateFile)
	if err := n.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.posts) != 0 {
		t.Fatalf("first run posted %v, want nothing", h.posts)
	}

	h.items = append([]string{rssItem("d", "New D"), rssItem("c", "New C")}, h.items...)
	if err := n.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.posts, ","); got != "New C,New D" {
		t.Fatalf("posts = %s, want New C,New D", got)
	}

	// Restart: a fresh courier on the same state file posts nothing again.
	h.posts = nil
	if err := h.courier(t, stateFile).Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.posts) != 0 {
		t.Fatalf("after restart posted %v, want nothing", h.posts)
	}
}

func TestFailedWebhookIsRetriedNextPoll(t *testing.T) {
	h := newHarness(t)
	stateFile := filepath.Join(t.TempDir(), "state.json")
	n := h.courier(t, stateFile)
	n.Poll(context.Background()) // seed empty feed

	h.items = []string{rssItem("x", "X")}
	h.failHook = true
	if err := n.Poll(context.Background()); err == nil {
		t.Fatal("expected error when webhook fails")
	}
	h.failHook = false
	if err := n.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.posts, ","); got != "X" {
		t.Fatalf("posts = %s, want X", got)
	}
}

func TestParseAtom(t *testing.T) {
	atom := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom">
<entry><id>urn:1</id><title>Atom One</title><link rel="alternate" href="https://example.com/1"/>
<summary>Sum</summary><published>2026-12-08T10:00:00Z</published></entry></feed>`
	items, err := ParseFeed(strings.NewReader(atom))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "urn:1" || items[0].Link != "https://example.com/1" || items[0].Published.IsZero() {
		t.Fatalf("got %+v", items)
	}
}

func TestPlainSummary(t *testing.T) {
	if got := plainSummary("<p>Hello &amp; <b>welcome</b></p>", 400); got != "Hello & welcome" {
		t.Fatalf("got %q", got)
	}
	if got := plainSummary("abcdef", 3); got != "abc…" {
		t.Fatalf("got %q", got)
	}
}

func TestStateIsBounded(t *testing.T) {
	s, _, _ := LoadState(filepath.Join(t.TempDir(), "s.json"))
	for i := 0; i < maxSeen+5; i++ {
		s.Add(string(rune('a'+i%26)) + string(rune(i)))
	}
	if len(s.Seen) != maxSeen || len(s.set) != maxSeen {
		t.Fatalf("seen=%d set=%d, want %d", len(s.Seen), len(s.set), maxSeen)
	}
}

func TestOneShotTestPostDoesNotTouchState(t *testing.T) {
	h := newHarness(t)
	stateFile := filepath.Join(t.TempDir(), "state.json")
	n := h.courier(t, stateFile)
	n.Poll(context.Background()) // seed: empty feed

	h.items = []string{rssItem("new", "Newest"), rssItem("old", "Older")}
	cfg := config{FeedURL: h.feed.URL, WebhookURL: h.hook.URL, StateFile: stateFile}

	var out strings.Builder
	if err := oneShot(context.Background(), http.DefaultClient, cfg, DefaultRender, false, &out); err != nil {
		t.Fatal(err)
	}
	if len(h.posts) != 0 || !json.Valid([]byte(out.String())) {
		t.Fatalf("-print posted %v or printed invalid JSON: %s", h.posts, out.String())
	}

	if err := oneShot(context.Background(), http.DefaultClient, cfg, DefaultRender, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.posts, ","); got != "Newest" {
		t.Fatalf("-test posted %s, want Newest", got)
	}

	// The real loop still delivers both, because the test POST didn't record anything.
	h.posts = nil
	if err := h.courier(t, stateFile).Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(h.posts, ","); got != "Older,Newest" {
		t.Fatalf("after test POST, loop posted %s, want Older,Newest", got)
	}
}
