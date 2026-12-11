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