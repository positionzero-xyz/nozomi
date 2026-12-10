package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Item is one article from the feed, reduced to what a Teams card needs.
type Item struct {
	ID        string
	Title     string
	Link      string
	Summary   string
	Published time.Time
}

// rawFeed decodes both RSS 2.0 (<rss><channel><item>) and Atom (<feed><entry>).
type rawFeed struct {
	Channel struct {
		Items []struct {
			GUID        string `xml:"guid"`
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
			PubDate     string `xml:"pubDate"`
		} `xml:"item"`
	} `xml:"channel"`
	Entries []struct {
		ID      string `xml:"id"`
		Title   string `xml:"title"`
		Summary string `xml:"summary"`
		Content string `xml:"content"`
		Updated string `xml:"updated"`
		Pub     string `xml:"published"`
		Links   []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

// ParseFeed returns the feed's items in document order (newest first for most feeds).
func ParseFeed(r io.Reader) ([]Item, error) {
	var f rawFeed
	dec := xml.NewDecoder(r)
	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("decode feed: %w", err)
	}

	var items []Item
	for _, it := range f.Channel.Items {
		items = append(items, Item{
			ID:        firstNonEmpty(it.GUID, it.Link, it.Title),
			Title:     strings.TrimSpace(it.Title),
			Link:      strings.TrimSpace(it.Link),
			Summary:   it.Description,
			Published: parseTime(it.PubDate),
		})
	}
	for _, e := range f.Entries {
		link := ""
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = l.Href
				break
			}
		}
		items = append(items, Item{
			ID:        firstNonEmpty(e.ID, link, e.Title),
			Title:     strings.TrimSpace(e.Title),
			Link:      strings.TrimSpace(link),
			Summary:   firstNonEmpty(e.Summary, e.Content),
			Published: parseTime(firstNonEmpty(e.Pub, e.Updated)),
		})
	}
	return items, nil
}

// FetchFeed GETs and parses the feed.
func FetchFeed(ctx context.Context, c *http.Client, url string) ([]Item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "nozomi/1.0 (+rss-to-teams)")
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, */*;q=0.8")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed returned %s", resp.Status)
	}
	return ParseFeed(io.LimitReader(resp.Body, 10<<20))
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
