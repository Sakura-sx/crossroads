-- name: CreateAccessToken :one
insert into access_tokens (user_id, token_hash, hint, name, scopes, expires_at)
values ($1, $2, $3, $4, $5, $6)
returning *;

-- name: CountLiveAccessTokens :one
select count(*) from access_tokens
where user_id = $1 and revoked_at is null and expires_at > now();

-- name: CountAccessTokensMadeSince :one
-- Revoked ones too, so making and revoking in a loop still runs out.
select count(*) from access_tokens where user_id = $1 and created_at > $2;

-- name: ListAccessTokens :many
-- Live ones first, newest first. Revoked and expired ones stay listed for a
-- week, so people see what happened to them.
select * from access_tokens
where user_id = $1 and coalesce(revoked_at, expires_at) > now() - interval '7 days'
order by (revoked_at is null and expires_at > now()) desc, created_at desc;

-- name: RevokeAccessToken :execrows
update access_tokens set revoked_at = now()
where id = $1 and user_id = $2 and revoked_at is null;

-- name: GetAccessTokenUser :one
-- The token and whose it is, if it can still be used.
select sqlc.embed(access_tokens), sqlc.embed(users) from access_tokens
join users on users.id = access_tokens.user_id
where access_tokens.token_hash = $1
    and access_tokens.revoked_at is null
    and access_tokens.expires_at > now();

-- name: TouchAccessToken :exec
-- At most once a minute, so a busy assistant doesn't write on every call.
update access_tokens set last_used_at = now()
where id = $1 and (last_used_at is null or last_used_at < now() - interval '1 minute');
