// Nozomi carries new articles from an RSS/Atom feed to a Microsoft Teams webhook.
package main

import (
	"context"
	"fmt"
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

func loadConfig() (config, error) {
	c := config{
		FeedURL:      os.Getenv("FEED_URL"),
		WebhookURL:   os.Getenv("WEBHOOK_URL"),
		StateFile:    envOr("STATE_FILE", "/data/state.json"),
		TemplateFile: os.Getenv("TEMPLATE_FILE"),
		Interval:     10 * time.Minute,
	}
	if c.FeedURL == "" || c.WebhookURL == "" {
		return c, fmt.Errorf("FEED_URL and WEBHOOK_URL are required")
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
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := loadConfig()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(2)
	}
	state, exists, err := LoadState(cfg.StateFile)
	if err != nil {
		log.Error("load state", "file", cfg.StateFile, "err", err)
		os.Exit(1)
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

	n := &Nozomi{
		Client:  &http.Client{Timeout: 30 * time.Second},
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
