-- +goose Up
-- What a staff member's AI assistant asked to do through the MCP server that
-- they have to approve on the site first (api/assistant_actions.go): changing
-- someone's role or tickets, paying, deciding a review. The assistant can't
-- approve its own request, however it's talked into it: only its owner,
-- signed in on the site, can. Each is the API request to make, kept until
-- it's approved, declined, or expires.
create table assistant_actions (
    id bigint generated always as identity primary key,
    user_id bigint not null references users (id) on delete cascade,
    token_id bigint not null references access_tokens (id) on delete cascade,
    tool text not null,
    -- The arguments as the assistant sent them, to show on the approval page.
    arguments jsonb not null,
    method text not null,
    path text not null,
    query text not null default '',
    body jsonb,
    status text not null default 'pending' check (status in ('pending', 'running', 'done', 'declined')),
    result_status int,
    result jsonb,
    created_at timestamptz not null default now(),
    expires_at timestamptz not null,
    decided_at timestamptz
);

create index on assistant_actions (user_id, created_at desc);

-- +goose Down
drop table assistant_actions;
