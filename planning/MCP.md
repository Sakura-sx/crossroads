# The Crossroads MCP server and assistant prompts

Participants can let their own AI assistant (Claude Code, Codex, Cursor, VS Code and others that speak MCP) work on their Crossroads projects: create one from the repo it's open in, fill in its details, and ship it once they say yes. Two pieces:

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

| Tool | Scope | What it runs |
|---|---|---|
| `whoami` | `projects:read` | Name, tickets, tickets per hour, the token's scopes and expiry. Never email or address. |
| `list_hackatime_projects` | `projects:read` | `GET /api/hackatime/projects` |
| `list_projects` | `projects:read` | `GET /api/projects` |
| `get_project` | `projects:read` | `GET /api/projects/{id}`, plus `ship_check` (ready, or what's missing) and its link |
| `create_project` | `projects:write` | `POST /api/projects` |
| `update_project` | `projects:write` | `PATCH /api/projects/{id}` |
| `ship_project` | `projects:ship` | `POST /api/projects/{id}/submissions`, only with `confirmed_by_user: true` |

Every tool calls the site's own handler, signed in as the token's owner (`runHandler`), so whose project it is, what can change in review, link checks, what shipping needs, Hackatime and fraud flags are all enforced in exactly one place. A handler's error comes back as a tool error with the same message the site shows. There is deliberately no delete tool.

## Security

- **Tokens only work on `/api/mcp`.** `auth.LoadAccessToken` reads the `Authorization` header on that one path and nowhere else, so a leaked token can't buy anything, review, change settings, or make more tokens.
- **The session cookie doesn't work on `/api/mcp`.** The middleware replaces whoever the cookie signed in with the token's owner, or nobody (`401`). Otherwise any page a participant visits could act through the server.
- **Stored as hashes.** Tokens are `xr_mcp_` + 26 base32 characters (130 bits, from `crypto/rand`). Only the SHA-256 is kept, like sessions; the list shows the last four characters. The prefix lets secret scanners spot one pasted into a repo.
- **Scopes.** Reading always; writing and shipping are opted into (shipping brings writing). `tools/list` only shows what the token may use, and `tools/call` checks again.
- **Expiry and limits.** 1, 7, 30 (default) or 90 days. Five working tokens per person, and 20 made a day, revoked ones included. Revoking takes effect on the next request. `last_used_at` is updated at most once a minute.
- **Shipping needs a yes.** `ship_project` is annotated destructive (clients ask before running it), refuses unless `confirmed_by_user` is `true`, and its description and every prompt tell the assistant to show a summary and wait for the person's yes first.
- **Prompts never contain a token.** Prompts get pasted into chats; they tell the assistant to send the person to Settings if it isn't connected, and never to ask for the token.
- **Abuse limits.** 60 calls a minute per token (burst 20, in memory), request bodies up to 256 KB, a browser `Origin` other than the site is refused (DNS rebinding), unknown `MCP-Protocol-Version` is `400`, and tool arguments with unknown fields are refused.
- **Audit log.** Every call is a `request` row by the token's owner (`/api/mcp`, with the JSON-RPC body), since the token middleware runs before `audit.Requests.Record`. Headers, so tokens, are never recorded.

- **Visits.** `visits.Record` runs before the token middleware, so an assistant's calls don't count as the person visiting the site.
- **OAuth discovery.** Clients that get a `401` look for `/.well-known/oauth-protected-resource`. The frontend answers that (and `oauth-authorization-server`) with a JSON `404` (`platform/src/routes/.well-known/`), so they show the server's message instead of failing to parse a page.
- **`confirmed_by_user` is a guard rail, not a lock.** The assistant sets it, so text in a repo could talk one into it. The real protections are that shipping is opt-in per token, and clients ask before running a tool marked destructive.

## Not done yet

- OAuth (so clients can connect without copying a token). The server answers `401` with a `Bearer` challenge but has no `/.well-known/oauth-protected-resource`.
- Uploading a screenshot through MCP. Assistants link an image in the repo instead.
