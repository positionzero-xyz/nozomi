package main

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Teams Workflows ("When a Teams webhook request is received") and legacy
// incoming webhooks both accept an Adaptive Card wrapped in a message.
type teamsMessage struct {
	Type        string            `json:"type"`
	Attachments []teamsAttachment `json:"attachments"`
}

type teamsAttachment struct {
	ContentType string `json:"contentType"`
	Content     any    `json:"content"`
}

// BuildCard turns an item into the webhook payload.
func BuildCard(it Item) teamsMessage {
	body := []any{
		map[string]any{"type": "TextBlock", "text": it.Title, "weight": "Bolder", "size": "Medium", "wrap": true},
	}
	if !it.Published.IsZero() {
		body = append(body, map[string]any{
			"type": "TextBlock", "text": it.Published.UTC().Format("2 Jan 2006 15:04 UTC"),
			"isSubtle": true, "spacing": "None", "size": "Small",
		})
	}
	if s := plainSummary(it.Summary, 400); s != "" {
		body = append(body, map[string]any{"type": "TextBlock", "text": s, "wrap": true})
	}
	card := map[string]any{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard",
		"version": "1.4",
		"body":    body,
	}
	if it.Link != "" {
		card["actions"] = []any{map[string]any{"type": "Action.OpenUrl", "title": "Read article", "url": it.Link}}
	}
	return teamsMessage{
		Type:        "message",
		Attachments: []teamsAttachment{{ContentType: "application/vnd.microsoft.card.adaptive", Content: card}},
	}
}

// PostItem renders one item and sends it to the webhook. Any 2xx counts as delivered.
func PostItem(ctx context.Context, c *http.Client, webhook string, render Render, it Item) error {
	payload, err := render(it)
	if err != nil {
		return fmt.Errorf("render: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("webhook returned %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

var (
	blockTagRE = regexp.MustCompile(`(?is)</?(p|br|div|li|ul|ol|h[1-6]|tr|td|blockquote|pre)\b[^>]*>`)
	tagRE      = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRE    = regexp.MustCompile(`\s+`)
)

// plainSummary strips HTML from a feed description and trims it to max runes.
// Block tags become spaces; inline tags (<b>, <a>, ...) vanish so "<b>x</b>." stays "x.".
func plainSummary(s string, max int) string {
	s = blockTagRE.ReplaceAllString(s, " ")
	s = html.UnescapeString(tagRE.ReplaceAllString(s, ""))
	s = strings.TrimSpace(spaceRE.ReplaceAllString(s, " "))
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max])) + "…"
	}
	return s
}
