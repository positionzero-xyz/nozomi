// Nozomi carries new articles from an RSS/Atom feed to a webhook (Teams, Discord, ...).
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type config struct {
	FeedURL      string
	WebhookURL   string
	Interval     time.Duration
	StateFile    string
	TemplateFile string
}

func loadConfig(needWebhook bool) (config, error) {
	c := config{
		FeedURL:      os.Getenv("FEED_URL"),
		WebhookURL:   os.Getenv("WEBHOOK_URL"),
		StateFile:    envOr("STATE_FILE", "/data/state.json"),
		TemplateFile: os.Getenv("TEMPLATE_FILE"),
		Interval:     10 * time.Minute,
	}
	if c.FeedURL == "" {
		return c, fmt.Errorf("FEED_URL is required")
	}
	if needWebhook && c.WebhookURL == "" {
		return c, fmt.Errorf("WEBHOOK_URL is required")
	}
	if v := os.Getenv("POLL_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute {
			return c, fmt.Errorf("POLL_INTERVAL must be a duration of at least 1m, got %q", v)
		}
		c.Interval = d
	}
	return c, nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	printOnly := flag.Bool("print", false, "render the newest feed item with the template, print the JSON, and exit (sends nothing)")
	testPost := flag.Bool("test", false, "POST the newest feed item to WEBHOOK_URL once and exit (state is not touched)")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg, err := loadConfig(!*printOnly)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(2)
	}

	render, tmplName := Render(DefaultRender), "built-in"
	if cfg.TemplateFile != "" {
		if render, err = LoadTemplate(cfg.TemplateFile); err != nil {
			log.Error("template", "file", cfg.TemplateFile, "err", err)
			os.Exit(2)
		}
		tmplName = cfg.TemplateFile
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client := &http.Client{Timeout: 30 * time.Second}

	if *printOnly || *testPost {
		if err := oneShot(ctx, client, cfg, render, *testPost, os.Stdout); err != nil {
			log.Error("one-shot failed", "err", err)
			os.Exit(1)
		}
		return
	}

	state, exists, err := LoadState(cfg.StateFile)
	if err != nil {
		log.Error("load state", "file", cfg.StateFile, "err", err)
		os.Exit(1)
	}
	n := &Nozomi{
		Client:  client,
		FeedURL: cfg.FeedURL, Webhook: cfg.WebhookURL, Render: render,
		State: state, Seeded: exists, Log: log,
	}
	log.Info("nozomi taking flight", "feed", cfg.FeedURL, "interval", cfg.Interval, "state", cfg.StateFile, "template", tmplName)

	t := time.NewTicker(cfg.Interval)
	defer t.Stop()
	for {
		if err := n.Poll(ctx); err != nil && ctx.Err() == nil {
			log.Warn("poll failed, will retry next tick", "err", err)
		}
		select {
		case <-ctx.Done():
			log.Info("landing")
			return
		case <-t.C:
		}
	}
}

// oneShot renders the newest feed item and either prints it (send=false) or
// POSTs it to the webhook (send=true). It never reads or writes state, so a
// test delivery can't make Nozomi skip a real one later.
func oneShot(ctx context.Context, c *http.Client, cfg config, render Render, send bool, out io.Writer) error {
	items, err := FetchFeed(ctx, c, cfg.FeedURL)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return fmt.Errorf("feed has no items to test with")
	}
	it := items[0]
	if !send {
		b, err := render(it)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s\n", b)
		return err
	}
	if err := PostItem(ctx, c, cfg.WebhookURL, render, it); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "test POST delivered: %s\n", it.Title)
	return err
}

// Nozomi is the courier: one Poll fetches the feed and delivers anything new.
type Nozomi struct {
	Client  *http.Client
	FeedURL string
	Webhook string
	Render  Render
	State   *State
	Seeded  bool // false until the first successful fetch has been recorded
	Log     *slog.Logger
}

func (n *Nozomi) Poll(ctx context.Context) error {
	items, err := FetchFeed(ctx, n.Client, n.FeedURL)
	if err != nil {
		return err
	}

	// First ever run: remember what's already there instead of flooding the channel.
	if !n.Seeded {
		for i := len(items) - 1; i >= 0; i-- {
			n.State.Add(items[i].ID)
		}
		if err := n.State.Save(); err != nil {
			return fmt.Errorf("save state: %w", err)
		}
		n.Seeded = true
		n.Log.Info("first run: seeded existing items without posting", "count", len(items))
		return nil
	}

	// Feeds list newest first; deliver oldest first so the channel reads in order.
	posted := 0
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.ID == "" || n.State.Has(it.ID) {
			continue
		}
		if err := PostItem(ctx, n.Client, n.Webhook, n.Render, it); err != nil {
			return fmt.Errorf("post %q: %w", it.Title, err)
		}
		n.State.Add(it.ID)
		if err := n.State.Save(); err != nil {
			return fmt.Errorf("save state: %w", err)
		}
		posted++
		n.Log.Info("delivered", "title", it.Title, "link", it.Link)
	}
	if posted == 0 {
		n.Log.Debug("nothing new")
	}
	return nil
}
