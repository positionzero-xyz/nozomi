package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTemplate(t *testing.T, src string) string {
	p := filepath.Join(t.TempDir(), "card.json.tmpl")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExampleTemplateRendersValidCard(t *testing.T) {
	render, err := LoadTemplate("examples/teams.json.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	b, err := render(Item{
		Title: `nginx2root: "worker" escape`, Link: "https://radar.cloudflare.com/zero-wire/nginx2root",
		Summary: "<p>Prioritize <b>patching</b>.</p>", Published: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	var m teamsMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`🚨 nginx2root: \"worker\" escape`, "Reviewed 18 Nov 2026", "Prioritize patching.", "zero-wire/nginx2root"} {
		if !strings.Contains(s, want) {
			t.Errorf("output missing %q:\n%s", want, s)
		}
	}
}

func TestTemplateWithoutJSONEscapingFailsAtStartup(t *testing.T) {
	// Fine for most titles, but breaks on the first one with a quote: caught at startup.
	_, err := LoadTemplate(writeTemplate(t, `{"text": "{{.Title}}"}`))
	if err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("err = %v, want a not-valid-JSON startup error", err)
	}
}

func TestTemplateTypoFailsAtStartup(t *testing.T) {
	if _, err := LoadTemplate(writeTemplate(t, `{"text": {{json .Tittle}}}`)); err == nil {
		t.Fatal("expected error for unknown field .Tittle")
	}
	if _, err := LoadTemplate(writeTemplate(t, `{"text": {{json .Title}`)); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestTemplateCanSendNonTeamsShape(t *testing.T) {
	// e.g. a Power Automate flow expecting its own schema.
	render, err := LoadTemplate(writeTemplate(t, `{"cve": {{json .ID}}, "url": {{json .Link}}, "when": {{json (date "2006-01-02" .Published)}}}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := render(Item{ID: "x@1", Link: "https://e.com", Published: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)})
	if got := string(b); got != `{"cve": "x@1", "url": "https://e.com", "when": "2026-12-09"}` {
		t.Fatalf("got %s", got)
	}
}

func TestDiscordExampleTemplate(t *testing.T) {
	render, err := LoadTemplate("examples/discord.json.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	type embed struct {
		Title, URL, Description, Timestamp string
		Color                              int
	}
	type payload struct {
		Username        string
		AllowedMentions struct{ Parse []string } `json:"allowed_mentions"`
		Embeds          []embed
	}
	decode := func(it Item) payload {
		b, err := render(it)
		if err != nil {
			t.Fatal(err)
		}
		var p payload
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return p
	}

	p := decode(Item{
		Title: `sshole "pre-auth"`, Link: "https://radar.cloudflare.com/zero-wire/sshole",
		Summary: "<p>Patch now @everyone.</p>", Published: time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC),
	})
	if len(p.Embeds) != 1 || p.Username != "Nozomi" {
		t.Fatalf("got %+v", p)
	}
	e := p.Embeds[0]
	if e.Title != `🚨 sshole "pre-auth"` || e.URL != "https://radar.cloudflare.com/zero-wire/sshole" ||
		e.Description != "Patch now @everyone." || e.Timestamp != "2026-11-05T00:00:00Z" || e.Color != 0xF38020 {
		t.Fatalf("embed = %+v", e)
	}
	if p.AllowedMentions.Parse == nil || len(p.AllowedMentions.Parse) != 0 {
		t.Fatalf("allowed_mentions.parse must be an empty list, got %v", p.AllowedMentions.Parse)
	}

	// No date in the feed: timestamp is left out, not sent empty.
	if ts := decode(Item{Title: "t", Link: "https://e.com"}).Embeds[0].Timestamp; ts != "" {
		t.Fatalf("timestamp = %q, want omitted", ts)
	}

	// Discord caps embed titles at 256 characters.
	long := decode(Item{Title: strings.Repeat("x", 400), Link: "https://e.com"}).Embeds[0].Title
	if n := len([]rune(long)); n > 256 {
		t.Fatalf("title is %d chars", n)
	}
}
