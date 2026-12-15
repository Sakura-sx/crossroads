-- +goose Up
-- Access tokens let a person's own AI assistant (Claude Code, Cursor and the
-- like) use their Crossroads account through the MCP server at /api/mcp
-- (api/mcp.go). Like sessions, only a SHA-256 of each token is kept, so a
-- leaked database can't be used as anyone. A token only works on /api/mcp,
-- only for its scopes, and only until it expires or is revoked.
create table access_tokens (
    id bigint generated always as identity primary key,
    user_id bigint not null references users (id) on delete cascade,
    token_hash bytea not null unique,
    -- The token's last four characters, so people can tell theirs apart.
    hint text not null,
    name text not null check (length(name) between 1 and 60),
    -- What it may do: projects:read, projects:write, projects:ship.
    scopes text[] not null check (cardinality(scopes) > 0),
    created_at timestamptz not null default now(),
    expires_at timestamptz not null,
    last_used_at timestamptz,
    revoked_at timestamptz
);

create index on access_tokens (user_id);

-- +goose Down
drop table access_tokens;
