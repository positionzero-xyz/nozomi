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

## Custom message template

The template is a Go [`text/template`](https://pkg.go.dev/text/template) file whose output is the **entire JSON body**
POSTed to the webhook, so you control the whole Adaptive Card, or can send any other JSON shape
(e.g. a Power Automate flow with its own schema). Two ready-made examples:

- [`examples/teams.json.tmpl`](examples/teams.json.tmpl): Adaptive Card with a red 🚨 title and an "Open advisory" button.
- [`examples/discord.json.tmpl`](examples/discord.json.tmpl): Discord embed in Cloudflare orange, posted as "Nozomi".
  Mentions are disabled, so feed text can never ping `@everyone`.

| In the template | |
|---|---|
| `.Title` `.Link` `.ID` | strings |
| `.Summary` | plain text, HTML stripped |
| `.SummaryHTML` | description as published |
| `.Published` | time; use with `date` |
| `{{json .Title}}` | JSON-escaped literal, quotes included. **Always use this for text**, never `"{{.Title}}"` |
| `{{.Summary \| trunc 300}}` | cut to 300 characters with `…` |
| `{{date "2 Jan 2006" .Published}}` | Go time layout; `""` if the feed has no date |

At startup Nozomi renders the template with a sample article that contains quotes and a backslash.
If the template fails to parse, uses an unknown field, or doesn't produce valid JSON, the container exits with the reason in its log.
You find out when you deploy, not when an advisory comes out.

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

## Teams and Discord at once

One Nozomi carries to one webhook. For several destinations, run one container per destination.
**Give each its own state volume.** If they shared one, whichever polled first would mark an advisory delivered and the other would never post it.

```yaml
# compose.yaml
services:
  nozomi-teams:
    image: nozomi
    restart: unless-stopped
    environment:
      WEBHOOK_URL: https://…teams…
      TEMPLATE_FILE: /etc/nozomi/teams.json.tmpl
    volumes:
      - nozomi-teams:/data
      - ./examples/teams.json.tmpl:/etc/nozomi/teams.json.tmpl:ro

  nozomi-discord:
    image: nozomi
    restart: unless-stopped
    environment:
      WEBHOOK_URL: https://discord.com/api/webhooks/…
      TEMPLATE_FILE: /etc/nozomi/discord.json.tmpl
    volumes:
      - nozomi-discord:/data
      - ./examples/discord.json.tmpl:/etc/nozomi/discord.json.tmpl:ro

volumes:
  nozomi-teams:
  nozomi-discord:
```

The image is shared, so the second container costs almost nothing on disk. A failure on one side (e.g. Discord rate-limiting) never holds up the other.

## Behaviour

- **First run** (no state file): records what's already in the feed and posts nothing.
- **After that**: each poll posts unseen items oldest first and saves state after each one.
  If the webhook fails, the poll stops and the next poll retries the same item, so nothing is lost or posted twice.
- Articles are identified by their `<guid>`. Zero Wire GUIDs include the advisory's review date
  (`nginx2root@2026-11-18`), so a re-reviewed advisory is posted again on purpose.
- The state file keeps the last 1000 IDs. Writes are atomic (temp file + rename).

## Image

Static Go binary on `scratch` with only CA certs added, about 9 MB. Runs as UID 65532. Standard library only.

## Test

```sh
go test ./...
```
