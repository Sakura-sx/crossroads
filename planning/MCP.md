# The Crossroads MCP server and assistant prompts

Anyone can let their own AI assistant (Claude Code, Codex, Cursor, VS Code and others that speak MCP) use Crossroads as them. A participant's can create a project from the repo it's open in, fill in its details, ship it once they say yes, and do what they'd do on the rest of the site; a reviewer's or an admin's can do what their role can, from the review queue to the admin pages. Two pieces:

- **The MCP server** at `POST /api/mcp` (`backend/api/mcp.go`), signed in with an **access token** each person makes in Settings → AI assistants (`backend/api/assistant.go`, `backend/auth/tokens.go`, `platform/src/lib/AssistantSettings.svelte`).
- **Prompts to copy** on the New Project page and the project page's Ship it panel (`platform/src/lib/AssistantPrompt.svelte`), served by `GET /api/assistant-prompts/{name}`. The MCP server offers the same prompts (`prompts/list`, `prompts/get`), so there's one text for both.

## Connecting

Settings → AI assistants makes a token and shows, once, the line to add the server:

```sh
claude mcp add --scope user --transport http crossroads https://crossroads.hackclub.com/api/mcp --header "Authorization: Bearer xr_mcp_…"
codex mcp add crossroads --url https://crossroads.hackclub.com/api/mcp --bearer-token-env-var CROSSROADS_TOKEN
```

VS Code takes `{"servers": {"crossroads": {"type": "http", "url": "…/api/mcp", "headers": {"Authorization": "Bearer xr_mcp_…"}}}}` in `mcp.json`; Cursor and most others the same under `mcpServers`.

It's under `/api` so the ingress, which already sends `/api` to the backend, needs no change.

## Protocol

Streamable HTTP, stateless: one JSON-RPC request per POST, one JSON response, no sessions and no server-sent events (`GET` and `DELETE` are `405`). Protocol versions `2025-11-25`, `2025-06-18` and `2025-03-26`. Methods: `initialize`, `ping`, `tools/list`, `tools/call`, `prompts/list`, `prompts/get`; notifications get `202`. Batches (JSON arrays) are refused, as the protocol dropped them in 2025-06-18.

## Tools

Seven are written by hand in `mcp.go`, for the project flow the prompts drive:

| Tool | Scope | What it does |
|---|---|---|
| `whoami` | `projects:read` | Name, tickets, tickets per hour, the token's scopes and expiry. Never email or address. |
| `list_hackatime_projects` | `projects:read` | `GET /api/hackatime/projects` |
| `list_projects` | `projects:read` | `GET /api/projects` |
| `get_project` | `projects:read` | `GET /api/projects/{id}`, plus `ship_check` (ready, or what's missing) and its link |
| `create_project` | `projects:write` | `POST /api/projects` |
| `update_project` | `projects:write` | `PATCH /api/projects/{id}` |
| `ship_project` | `projects:ship` | `POST /api/projects/{id}/submissions`, only with `confirmed_by_user: true` |

The rest, over a hundred, are the API's own routes (`mcp_catalog.go`):

- `go run ./api/mcpgen` (`go generate ./api`) reads the code and writes `mcp_routes_gen.go`: every route `Routes` serves, with a JSON Schema of the body its handler decodes and the query parameters it reads. It type-checks the package, so a body's fields, enums (sqlc's constants) and `optional[T]` come out exactly as `decode` reads them.
- `mcpCatalog` says what each route is: a tool (name, scope, description, whether it needs `confirmed_by_user`, extra notes on arguments), or why it isn't one. `TestMCPCatalogCoversRoutes` fails when a route is added without a decision, and `TestMCPRoutesUpToDate` when the generated file is stale.
- A tool's arguments are the route's path parameters (`{projectID}` is `project_id`), its query parameters and its body's fields. A body that isn't an object (`admin_set_box_drops`) is one argument.

| Prefix | Scopes | Covers |
|---|---|---|
| (none) | `account:read`, `account:write`, `shop:buy`, `projects:*` | Your shop, orders, boxes, stamps, profile, votes, stars, derby pick; buying and opening boxes; deleting a project and recounting a ship |
| `review_` | `review:read`, `review:write` | Queues, ships, stats, pay and invoices, claiming, decisions, comments, reopening, hard reject checks, pre-reviews, templates |
| `admin_` | `admin:read`, `admin:write` | Activity, people, reports, roles, review settings, stamps and boxes, derby, milestones, shop items, orders |
| `admin_` | `admin:payouts` | HCB grants and settings, reviewer pay, invoices, crunch periods: anything that moves money |
| `superadmin_` | `superadmin` | The audit log and Slack announcements |

Not tools: routes other services call with their own secret, the access-token routes, uploads (files, not JSON), the site's own bookkeeping (usage pings, "seen"), and connecting HCB (an OAuth sign-in on HCB's site). Each says why in the catalog.

Every tool, hand-written or not, is a request to the API's own router (`mcpRequest`), signed in as the token's owner. The route's role check (`auth.RequireRole`), its handler's rules (whose project it is, what can change in review, what a reviewer can decide, what a ship needs) and the audit log all apply exactly as when they click the button on the site, in one place. A handler's error comes back as a tool error with the message the site shows.

## Security

- **Tokens only sign anyone in on `/api/mcp`.** `auth.LoadAccessToken` reads the `Authorization` header on that one path and nowhere else. A token reaches the API only through the tools its scopes allow, never by calling a route itself, and never the access-token routes.
- **The session cookie doesn't work on `/api/mcp`.** The middleware replaces whoever the cookie signed in with the token's owner, or nobody (`401`). Otherwise any page a participant visits could act through the server.
- **Stored as hashes.** Tokens are `xr_mcp_` + 26 base32 characters (130 bits, from `crypto/rand`). Only the SHA-256 is kept, like sessions; the list shows the last four characters. The prefix lets secret scanners spot one pasted into a repo.
- **Scopes.** Reading your projects always; everything else is opted into, and writing brings its reading (`auth.ScopeImplies`). `tools/list` only shows what the token may use, and `tools/call` checks again.
- **Staff scopes follow the role.** `review:*` needs reviewer or admin, `admin:*` admin, `superadmin` superadmin (`auth.ScopeAllowed`). Settings only offers what someone's role allows, making a token refuses the rest, and `auth.HasScope` checks the owner's role on every call, so someone who loses a role loses it through their tokens at once. Behind that, each route still has its own `RequireRole`. A token with any staff scope lasts 7 days at most.
- **Personal details stay out.** `mcpRedact` replaces `email`, `address`, `shipping_address`, `ip`, `user_agent` and the like, wherever they are in an answer (the audit log's bodies included), with "(hidden from assistants)". Names and Slack IDs stay; staff work needs them. Participants are teenagers, and their details shouldn't go to an AI provider because a staffer's assistant listed orders.
- **Asking first.** Every tool that spends tickets or money, can't be undone, or acts on other people needs `confirmed_by_user: true` and is annotated destructive. Every `admin:write`, `admin:payouts` and HCB tool does (a test checks). Review decisions do, and the server's instructions say a person makes every review decision.
- **Expiry and limits.** 1, 7, 30 (default) or 90 days. Five working tokens per person, and 20 made a day, revoked ones included. Revoking takes effect on the next request. `last_used_at` is updated at most once a minute.
- **Shipping needs a yes.** `ship_project` is annotated destructive (clients ask before running it), refuses unless `confirmed_by_user` is `true`, and its description and every prompt tell the assistant to show a summary and wait for the person's yes first.
- **Big answers are cut.** A tool's text stops at 200 KB, with a note to ask for less.
- **Prompts never contain a token.** Prompts get pasted into chats; they tell the assistant to send the person to Settings if it isn't connected, and never to ask for the token.
- **Abuse limits.** 60 calls a minute per token (burst 20, in memory), request bodies up to 256 KB, a browser `Origin` other than the site is refused (DNS rebinding), unknown `MCP-Protocol-Version` is `400`, and tool arguments with unknown fields are refused.
- **Audit log.** Each change a tool makes is recorded as the API request it made (`API.Audit`, the same `audit.Requests.Record` main.go uses): the route, its parameters, the body, the person it was about, the caller's IP and user agent, and `access_token` (id and name). The call to `/api/mcp` itself isn't recorded, since it's those requests that change anything. Headers, so tokens, never are.

- **Visits.** `visits.Record` runs before the token middleware, so an assistant's calls don't count as the person visiting the site.
- **OAuth discovery.** Clients that get a `401` look for `/.well-known/oauth-protected-resource`. The frontend answers that (and `oauth-authorization-server`) with a JSON `404` (`platform/src/routes/.well-known/`), so they show the server's message instead of failing to parse a page.
- **`confirmed_by_user` is a guard rail, not a lock.** The assistant sets it, so text in a repo or a project description could talk one into it. The real protections are that each power is opt-in per token, staff tokens are short-lived, clients ask before running a tool marked destructive, and every change is in the audit log with the token that made it.

## Not done yet

- OAuth (so clients can connect without copying a token). The server answers `401` with a `Bearer` challenge but has no `/.well-known/oauth-protected-resource`.
- CSV exports through MCP: the `format=csv` parameters are left out, and tools answer JSON.
- Some clients (Cursor) only take about 40 tools. A token with every staff scope has over a hundred; make narrower tokens for those.
- Uploading a screenshot through MCP. Assistants link an image in the repo instead.
