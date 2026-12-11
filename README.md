# Nozomi

Carries new articles from an RSS or Atom feed to a Microsoft Teams webhook, one Adaptive Card per article.
By default the feed is Cloudflare Radar's [Zero Wire](https://radar.cloudflare.com/zero-wire) CVE advisories.
Named after the blue bird in *Liz and the Blue Bird*.

## Run

```sh
docker build -t nozomi .
docker run -d --name nozomi --restart unless-stopped \
  -e WEBHOOK_URL='https://…' \
  -v nozomi-data:/data \
  nozomi
```

| Env | Default | |
|---|---|---|
| `FEED_URL` | `https://radar.cloudflare.com/zero-wire/rss` (set in the image) | RSS 2.0 or Atom feed |
| `WEBHOOK_URL` | (required) | Teams Workflows webhook URL, or a legacy incoming webhook URL |
| `POLL_INTERVAL` | `10m` | Go duration, at least `1m` |
| `STATE_FILE` | `/data/state.json` | IDs already delivered |
| `TEMPLATE_FILE` | (unset: built-in card) | Custom message template, see below |

## Flavors of deployment

The image is `scratch` (no shell), so the template comes in as a file. Pick whichever fits how you deploy:

```sh
# docker run: bind-mount it read-only
docker run -d -e WEBHOOK_URL='https://…' -v nozomi-data:/data \
  -v "$PWD/card.json.tmpl:/etc/nozomi/card.json.tmpl:ro" \
  -e TEMPLATE_FILE=/etc/nozomi/card.json.tmpl nozomi
```

```yaml
# compose.yaml
services:
  nozomi:
    image: nozomi
    restart: unless-stopped
    environment:
      WEBHOOK_URL: https://…
      TEMPLATE_FILE: /etc/nozomi/card.json.tmpl
    volumes:
      - nozomi-data:/data
      - ./card.json.tmpl:/etc/nozomi/card.json.tmpl:ro
volumes:
  nozomi-data:
```

```sh
# Kubernetes: ConfigMap mounted at /etc/nozomi, TEMPLATE_FILE=/etc/nozomi/card.json.tmpl
kubectl create configmap nozomi-template --from-file=card.json.tmpl
```

```dockerfile
# Or bake it into your own image
FROM nozomi
COPY card.json.tmpl /etc/nozomi/card.json.tmpl
ENV TEMPLATE_FILE=/etc/nozomi/card.json.tmpl
```

The template is read once at startup, so restart the container after you edit it.

## Test POST

Two one-off flags, both using the newest item in the feed. Neither reads nor writes the state file,
so a test never stops the real loop from delivering that item.

```sh
# Render with your template and print the JSON. Sends nothing, needs no WEBHOOK_URL.
docker run --rm -v "$PWD/examples:/etc/nozomi:ro" \
  -e TEMPLATE_FILE=/etc/nozomi/discord.json.tmpl nozomi -print

# Actually POST it once to the webhook, then exit (exit code 1 + the webhook's reply on failure).
docker run --rm -v "$PWD/examples:/etc/nozomi:ro" \
  -e TEMPLATE_FILE=/etc/nozomi/discord.json.tmpl \
  -e WEBHOOK_URL='https://discord.com/api/webhooks/…' nozomi -test

# Against an already-running container's settings (compose):
docker compose run --rm nozomi-discord -test
```