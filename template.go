package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/template"
	"time"
)

// Render turns an item into the exact bytes POSTed to the webhook.
type Render func(Item) ([]byte, error)

// DefaultRender is the built-in Adaptive Card, used when no template is configured.
func DefaultRender(it Item) ([]byte, error) { return json.Marshal(BuildCard(it)) }

// TemplateData is what a template sees as ".".
type TemplateData struct {
	ID          string
	Title       string
	Link        string
	Summary     string // plain text, HTML stripped
	SummaryHTML string // as published in the feed
	Published   time.Time
}

var templateFuncs = template.FuncMap{
	// json renders any value as a JSON literal: {{json .Title}} -> "F5 \"BIG-IP\" ..."
	"json": func(v any) (string, error) {
		b, err := json.Marshal(v)
		return string(b), err
	},
	// trunc cuts a string to n characters, adding "…": {{.Summary | trunc 300}}
	"trunc": func(n int, s string) string {
		if r := []rune(s); len(r) > n {
			return strings.TrimSpace(string(r[:n])) + "…"
		}
		return s
	},
	// date formats a time with a Go layout, "" for a missing date: {{date "2 Jan 2006" .Published}}
	"date": func(layout string, t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(layout)
	},
}

// sampleItem is used to check a template at startup. Its title contains a quote
// and a backslash so a template that forgets {{json ...}} fails now, not on the
// first advisory that happens to contain one.
var sampleItem = Item{
	ID:        "nozomi-startup-check@2018-04-21",
	Title:     `Sample "quoted" title with a back\slash`,
	Link:      "https://example.com/advisory?a=1&b=2",
	Summary:   "<p>Line one.</p>\n<p>Line \"two\".</p>",
	Published: time.Date(2018, 4, 21, 0, 0, 0, 0, time.UTC),
}

// LoadTemplate reads a Go text/template file whose output is the whole webhook
// JSON body, and checks it renders valid JSON before returning.
func LoadTemplate(path string) (Render, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New(path).Funcs(templateFuncs).Option("missingkey=error").Parse(string(src))
	if err != nil {
		return nil, err
	}
	render := func(it Item) ([]byte, error) {
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, TemplateData{
			ID: it.ID, Title: it.Title, Link: it.Link,
			Summary: plainSummary(it.Summary, 1<<20), SummaryHTML: it.Summary,
			Published: it.Published,
		}); err != nil {
			return nil, err
		}
		if !json.Valid(buf.Bytes()) {
			return nil, fmt.Errorf("template output is not valid JSON (wrap text fields in {{json ...}}): %s", buf.String())
		}
		return buf.Bytes(), nil
	}
	if _, err := render(sampleItem); err != nil {
		return nil, fmt.Errorf("startup check: %w", err)
	}
	return render, nil
}
