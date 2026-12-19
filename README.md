<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/banner-dark.webp">
    <img alt="Vitrine: self-hosted artifacts for your team and its AI" src="docs/images/banner-light.webp" width="100%">
  </picture>
</p>

<p align="center">
  <b>Your AI makes dashboards, docs, decks and small apps. Vitrine is where they live.</b><br>
  Open source and self-hosted. Publish from any MCP client, review and share behind your own SSO.
</p>

<p align="center">
  <a href="https://github.com/qjoly/vitrine/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/qjoly/vitrine/ci.yml?branch=main&label=CI&labelColor=2B2825"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/qjoly/vitrine?labelColor=2B2825&color=E2553A"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/qjoly/vitrine?logo=go&logoColor=white&labelColor=2B2825&color=E2553A"></a>
  <a href="https://github.com/qjoly/vitrine/pkgs/container/vitrine"><img alt="Container image" src="https://img.shields.io/badge/docker-ghcr.io%2Fqjoly%2Fvitrine-E2553A?logo=docker&logoColor=white&labelColor=2B2825"></a>
  <a href="#connect-your-ai"><img alt="Works with Claude, Codex and Mistral" src="https://img.shields.io/badge/MCP-Claude%20%C2%B7%20Codex%20%C2%B7%20Mistral-E2553A?labelColor=2B2825"></a>
</p>

<p align="center">
  <a href="https://vitrine-demo.mocha.thoughtless.eu"><b>Live demo</b></a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#connect-your-ai">Connect your AI</a> ·
  <a href="#features">Features</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="docs/architecture.md">Architecture</a>
</p>

https://github.com/user-attachments/assets/5c75b323-ccc4-4655-8d39-79e6a01ad53e

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/home-dark.webp">
  <img alt="Vitrine home: recent artifacts published by the team and their AI assistants" src="docs/images/home-light.webp">
</picture>

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/how-it-works-dark.png">
  <img alt="Ask your assistant, it publishes a page through MCP, teammates review it, the assistant reads the comments and ships the next version" src="docs/images/how-it-works-light.png">
</picture>

| | |
|---|---|
| ![Comments pinned to elements, answered by the assistant](docs/images/review.webp) | ![Every publish is a version, with diffs](docs/images/history.webp) |
| **Review**: comments pinned to elements, answered and resolved by the assistant. | **History**: every publish is a version, with diff and restore. |
| ![A live retro board shared by the team](docs/images/retro.webp) | ![Connect Claude Code or any MCP client](docs/images/connect.webp) |
| **Live pages**: pages store data and update for everyone in real time. | **Connect AI**: one command for Claude Code, OAuth for any MCP client. |

## Features

- **Publish from any LLM** through the built-in MCP server (`/mcp`, OAuth or token) or the REST API, plus an
  agent skill that teaches the model to make pages that look crafted.
- **Versioned artifacts**: every publish is a version, with history, diff, restore and live reload while
  the model iterates.
- **Live co-editing**: editors change the code together in the browser, with each other's cursors and a live
  preview; edits are saved as versions.
- **Visual editing**: editors change HTML and Markdown pages in place (edit text, drag blocks, duplicate or
  delete them), review the list of changes and save them as a version, without touching code.
- **Export**: download any page as a PDF (slides one per page) or a full-page PNG, to send it outside Vitrine.
- **HTML, React, Markdown, SVG**: `index.html`, `App.jsx` (compiled server-side, npm imports via esm.sh),
  `.md` documents with callouts and Mermaid.
- **Design kit** (`/_kit/kit.css`): tokens, components, dataviz palette, dark mode, slides, print; follows
  your brand accent.
- **Runtime for pages**: per-user and shared storage with live updates, a document database with access rules,
  live rooms, uploads, optional AI, dictation and reading aloud, comments and the viewer's Share/Comment buttons, people and theme. `localStorage` just works. Pages written for Claude.ai (`window.storage`, `window.claude`) run unchanged.
- **Collaboration**: comments pinned to elements, favorites, tags, templates, forks, trash, files copied
  between artifacts, notifications (in the app, by email when SMTP is set, and to a Slack, Discord, ntfy or signed JSON webhook)
  on artifacts you own or follow, who has seen your pages, and a weekly email digest.
- **Sharing**: private, specific people or groups, whole organization, or public link; embeds.
- **Link previews**: pasted links unfurl in Slack, Teams, Discord or Notion with a generated card image and oEmbed;
  private pages show a generic card.
- **Auth**: native OIDC (groups → admin/allowed), local accounts, guests who only see what is shared with them,
  personal tokens, OAuth 2.1 for MCP clients.
- **Ops**: single binary, SQLite or Postgres, audit log, Helm chart.

## Quick start

```bash
docker run -d --name vitrine -p 8080:8080 -v vitrine-data:/data \
  -e VITRINE_PUBLIC_URL=http://localhost:8080 \
  -e VITRINE_ADMIN_EMAIL=admin@example.com -e VITRINE_ADMIN_PASSWORD=change-me-please \
  ghcr.io/qjoly/vitrine:latest
```

Open http://localhost:8080 and sign in as `admin@example.com`.

Full demo with Postgres and an OIDC provider (Dex):

```bash
docker compose -f deploy/docker-compose.yml up --build
```

Kubernetes:

```bash
helm install vitrine oci://ghcr.io/qjoly/charts/vitrine --version 0.2.3 --set publicUrl=https://vitrine.example.com
```

See `deploy/helm/vitrine/values.yaml` for every value. `latest` is the newest release; `main` follows the main branch.

### Try the demo

Open the public demo at **[vitrine-demo.mocha.thoughtless.eu](https://vitrine-demo.mocha.thoughtless.eu)** and click
**Enter the demo**. It resets every night at 03:00 (Paris time). To share it, link its public
[welcome page](https://vitrine-demo.mocha.thoughtless.eu/a/welcome): it opens signed out.

Demo mode starts a sample team workspace: pages with version history, comments, live data, and one shared account
shown on the login page. To run it locally:

```bash
docker run --rm -p 8080:8080 -e VITRINE_PUBLIC_URL=http://localhost:8080 -e VITRINE_DEMO=true \
  -e VITRINE_DEMO_NOTICE="Resets on every restart." ghcr.io/qjoly/vitrine:latest
```

Open http://localhost:8080 and click **Enter the demo**. The showcase is only seeded on an empty database, so without
a volume every restart starts fresh. Sign-up, public links, webhooks, email and AI are off, and the shared account
cannot change its password, email or profile. With Helm: `--set demo.enabled=true --set persistence.enabled=false`.

## Connect your AI

MCP endpoint: `https://<your-vitrine>/mcp`.

- **Claude Code**: `claude mcp add --transport http vitrine https://vitrine.example.com/mcp`, then `/mcp` to sign in
  with your SSO. With a token instead: add `--header "Authorization: Bearer vt_…"` (create it in Settings → API tokens).
- **Claude Desktop / claude.ai / other MCP clients**: add a custom connector with the same URL; OAuth sign-in goes
  through Vitrine (and your IdP).
- **Skill**: download it from Settings → Connect, or

  ```bash
  curl -fsSL https://vitrine.example.com/api/skill.zip -o /tmp/vitrine-skill.zip
  unzip -o /tmp/vitrine-skill.zip -d ~/.claude/skills/
  ```

Then ask: *"Make a dashboard of these numbers and publish it on Vitrine."*

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `VITRINE_LISTEN` | `:8080` | Listen address |
| `VITRINE_PUBLIC_URL` | `http://localhost:8080` | App URL (cookies, OAuth redirects, links) |
| `VITRINE_CONTENT_URL` | public URL | Origin serving artifact content — use a separate host in production |
| `VITRINE_DATABASE_URL` | `sqlite://vitrine.db` (`/data` in the image) | `sqlite:///path` or `postgres://…` |
| `VITRINE_SECRET` | generated | Signing key for sessions and content tokens, at least 32 characters — set it explicitly |
| `VITRINE_OIDC_ISSUER` | | Enables OIDC login |
| `VITRINE_OIDC_CLIENT_ID` / `_CLIENT_SECRET` | | OIDC client (redirect URI: `<public>/auth/oidc/callback`) |
| `VITRINE_OIDC_SCOPES` | `openid profile email` | Add `groups` if your IdP needs it |
| `VITRINE_OIDC_NAME` | `Single sign-on` | Login button label |
| `VITRINE_OIDC_GROUPS_CLAIM` | `groups` | Claim holding group names |
| `VITRINE_OIDC_ADMIN_GROUPS` | | Comma-separated groups granted admin |
| `VITRINE_OIDC_ALLOWED_GROUPS` | | If set, only these groups may sign in |
| `VITRINE_OIDC_AUTO_REDIRECT` | `false` | Skip the login page, go straight to the IdP |
| `VITRINE_PASSWORD_LOGIN` | `true` | Allow email/password accounts |
| `VITRINE_SIGNUP` | `false` | Allow self-registration |
| `VITRINE_ADMIN_EMAIL` / `_PASSWORD` | | Bootstrap admin, created at startup if missing |
| `VITRINE_DEMO` | `false` | Public demo: a shared account shown on the login page, a seeded showcase, and sign-up, public links, webhooks, email and AI turned off |
| `VITRINE_DEMO_EMAIL` / `_PASSWORD` | `demo@example.com` / `vitrine-demo` | The shared demo account (password: 10 characters or more) |
| `VITRINE_DEMO_NOTICE` | | Shown in the demo banner, e.g. `Resets every night.` |
| `VITRINE_ALLOW_PUBLIC` | `true` | Allow public links |
| `VITRINE_ARTIFACT_NETWORK` | `cdn` | Network allowed to pages: `cdn` (known CDNs), `open`, `none` |
| `VITRINE_ARTIFACT_ALLOWED_HOSTS` | | Extra hosts pages may load from / call — scripts, styles, fonts, fetch, frames. e.g. `https://assets.example.com` to serve self-hosted fonts from your own CDN/host |
| `VITRINE_ESM_CDN` | `https://esm.sh` | Where React artifacts resolve npm imports (point to a mirror if needed) |
| `VITRINE_AI_PROVIDER` | | `anthropic` or `openai` (any OpenAI-compatible API) — enables `vitrine.sample` in pages |
| `VITRINE_AI_BASE_URL` / `_API_KEY` / `_MODEL` | | Provider endpoint, key and model (Anthropic default: `claude-opus-5-5`) |
| `VITRINE_AI_MODEL_QUICK` / `_COMPLEX` | `_MODEL` | Models for the `quick` and `complex` tiers pages can ask for |
| `VITRINE_AI_IMAGES` | `true` | Accept image inputs (turn off for text-only models) |
| `VITRINE_AI_EFFORT` | `medium` | Anthropic effort level; `none` to omit it |
| `VITRINE_AI_RATE_LIMIT` | `20` | AI calls per user per minute |
| `VITRINE_SMTP_URL` | | `smtp://user:pass@host:587` (STARTTLS) or `smtps://…:465` — enables notification emails |
| `VITRINE_SMTP_FROM` | | Sender, e.g. `Vitrine <vitrine@example.com>` (required with `VITRINE_SMTP_URL`) |
| `VITRINE_DIGEST` | `mon 08:00` | When the weekly digest email goes out (UTC weekday and time), or `off` |
| `VITRINE_WEBHOOKS` | `true` | Let members send their notifications to a webhook |
| `VITRINE_WEBHOOK_ALLOW_PRIVATE` | `false` | Allow webhooks to private and loopback addresses (self-hosted chat) |
| `VITRINE_MAX_FILE_SIZE` / `_ARTIFACT_SIZE` | `10MB` / `50MB` | Upload limits |
| `VITRINE_SESSION_TTL` | `720h` | Session lifetime |
| `VITRINE_VIEW_TOKEN_TTL` | `12h` | Lifetime of signed content URLs |
| `VITRINE_REACT_VERSION` | `19` | React major used by React artifacts |
| `VITRINE_LOG_FORMAT` / `_LEVEL` | `text` / `info` | `text` or `json`; `debug`, `info`, `warn`, `error` |

CLI: `vitrine serve`, `vitrine user create --email E [--name N] [--password P] [--admin]`, `vitrine user passwd --email E --password P`,
`vitrine token create --email E [--name N] [--days D]` (prints a token for CI), `vitrine version`.
Health check: `GET /healthz`.

## Architecture

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/architecture-dark.png">
  <img alt="Vitrine architecture: browsers, MCP clients and scripts talk to one Go binary; artifacts run in a sandboxed content origin; SQLite or Postgres, OIDC and an optional LLM provider behind it" src="docs/images/architecture-light.png">
</picture>

## Security model

- Artifact content is untrusted. It is served with `Content-Security-Policy: sandbox …` (no `allow-same-origin`),
  so pages always run in an opaque origin: no access to the app, its cookies or its API, even if opened directly.
- Pages load files through short-lived signed URLs (`/c/<token>/…`) bound to one artifact version and one viewer.
- A separate content origin (`VITRINE_CONTENT_URL`, e.g. `usercontent.example.com`) adds browser-level isolation:
  recommended in production.
- What a page can reach on the network is an admin policy (`VITRINE_ARTIFACT_NETWORK` + `VITRINE_ARTIFACT_ALLOWED_HOSTS`).
  When the CSP blocks a resource (font, script, fetch…), the page shows a dismissible banner naming the blocked
  host and directive, so users see why something is missing instead of a silent failure.
- Sessions are HttpOnly cookies; API mutations require a same-origin request. Tokens are stored hashed.
  Every sensitive action lands in the audit log.

## Development

```bash
make dev      # API on :8080 + Vite on http://localhost:5173 (admin@localhost / admin-password)
make test     # Go tests + typecheck
make e2e      # Playwright suite against a throwaway server (docs/testing.md)
make lint     # gofmt, go vet, golangci-lint (as in CI)
make build    # bin/vitrine with the SPA embedded
```

Architecture and API contract: [`docs/architecture.md`](docs/architecture.md).
LLM guides served by the MCP `guide` tool: `internal/mcp/guides/`. Design kit: `internal/kit/assets/` (open
`kit-demo.html` through a running instance at `/_kit/kit-demo.html`).

## License

Apache-2.0
