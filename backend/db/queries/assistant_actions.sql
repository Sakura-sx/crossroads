-- name: CreateAssistantAction :one
insert into assistant_actions (user_id, token_id, tool, arguments, method, path, query, body, expires_at)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
returning *;

-- name: CountPendingAssistantActions :one
-- Waiting ones, so one assistant can't bury its owner in requests.
select count(*) from assistant_actions
where user_id = $1 and status = 'pending' and expires_at > now();

-- name: GetAssistantAction :one
select sqlc.embed(assistant_actions), access_tokens.name as token_name
from assistant_actions
join access_tokens on access_tokens.id = assistant_actions.token_id
where assistant_actions.id = $1 and assistant_actions.user_id = $2;

-- name: StartAssistantAction :one
-- Takes a waiting action to run it, once: a second approval finds nothing.
update assistant_actions set status = 'running', decided_at = now()
where id = $1 and user_id = $2 and status = 'pending' and expires_at > now()
returning *;

-- name: FinishAssistantAction :exec
update assistant_actions set status = 'done', result_status = $2, result = $3
where id = $1;

-- name: DeclineAssistantAction :execrows
update assistant_actions set status = 'declined', decided_at = now()
where id = $1 and user_id = $2 and status = 'pending';

-- name: GetLiveAccessToken :one
select * from access_tokens
where id = $1 and user_id = $2 and revoked_at is null and expires_at > now();
