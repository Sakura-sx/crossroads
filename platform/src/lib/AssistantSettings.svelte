<script>
	// Settings → AI assistants: the access tokens a person's own assistant
	// connects to the Crossroads MCP server with (backend/api/assistant.go).
	// A new token is shown once, with the line to add it to each assistant;
	// after that only its last four characters are known.
	import { onMount } from 'svelte';
	import { api, get } from './api.js';
	import { date } from './format.js';

	const SCOPE_LABELS = {
		'projects:read': 'See your projects and Hackatime',
		'projects:write': 'Create and edit projects',
		'projects:ship': 'Ship projects (it asks you first)',
		'account:read': 'See your tickets, orders, boxes, stamps and the shop',
		'account:write': 'Change your profile, votes and stamps',
		'shop:buy': 'Spend tickets and open boxes (it asks you first)',
		'review:read': 'See the review queues and ships',
		'review:write': 'Claim ships and record your review decisions (it asks you first)',
		'admin:read': 'See the admin pages: people, orders, stats, pay',
		'admin:write': 'Change things as an admin (it asks you first)',
		'admin:payouts': 'Send money: HCB grants and reviewer pay (it asks you first)',
		superadmin: 'Read the audit log and write announcements'
	};
	// The groups the form shows, and what each scope needs (auth.ScopeImplies).
	const GROUPS = [
		{ title: 'Your projects', scopes: ['projects:read', 'projects:write', 'projects:ship'] },
		{ title: 'Your account', scopes: ['account:read', 'account:write', 'shop:buy'] },
		{ title: 'Your role', staff: true, scopes: ['review:read', 'review:write', 'admin:read', 'admin:write', 'admin:payouts', 'superadmin'] }
	];
	const IMPLIES = {
		'projects:ship': ['projects:write'],
		'account:write': ['account:read'],
		'shop:buy': ['account:read'],
		'review:write': ['review:read'],
		'admin:write': ['admin:read'],
		'admin:payouts': ['admin:read']
	};
	const STAFF = GROUPS[2].scopes;

	let data = $state(null); // { tokens, mcp_url, scopes (the ones this person can give), days, staff_days }
	let error = $state('');
	let name = $state('');
	let chosen = $state(['projects:read', 'projects:write']);
	let days = $state(30);
	let creating = $state(false);
	let created = $state(null); // the new token, shown once
	let client = $state('claude');
	let copiedWhat = $state('');

	async function load() {
		try {
			data = await get('/access-tokens');
		} catch (e) {
			error = e.message;
		}
	}
	onMount(load);

	async function create(e) {
		e.preventDefault();
		error = '';
		creating = true;
		try {
			created = await api('POST', '/access-tokens', { name, scopes: chosen, expires_in_days: days });
			name = '';
			await load();
		} catch (err) {
			error = err.message;
		} finally {
			creating = false;
		}
	}

	async function revoke(token) {
		if (!confirm(`Revoke "${token.name}"? The assistant using it stops working with Crossroads right away.`)) return;
		error = '';
		try {
			await api('DELETE', `/access-tokens/${token.id}`);
			if (created?.id === token.id) created = null;
			await load();
		} catch (e) {
			error = e.message;
		}
	}

	// The token goes in a header, never in a prompt or a URL.
	const setup = $derived(
		created && {
			claude: `claude mcp add --scope user --transport http crossroads ${created.mcp_url} --header "Authorization: Bearer ${created.token}"`,
			codex: `codex mcp add crossroads --url ${created.mcp_url} --bearer-token-env-var CROSSROADS_TOKEN\n\n# and in your shell profile (~/.zshrc or ~/.bashrc):\nexport CROSSROADS_TOKEN=${created.token}`,
			vscode: `// in .vscode/mcp.json, or your user mcp.json\n` + JSON.stringify({ servers: { crossroads: { type: 'http', url: created.mcp_url, headers: { Authorization: `Bearer ${created.token}` } } } }, null, 2),
			json: JSON.stringify({ mcpServers: { crossroads: { type: 'http', url: created.mcp_url, headers: { Authorization: `Bearer ${created.token}` } } } }, null, 2)
		}
	);
	const CLIENTS = { claude: 'Claude Code', codex: 'Codex', vscode: 'VS Code', json: 'Cursor and others' };

	async function copy(what, text) {
		try {
			await navigator.clipboard.writeText(text);
			copiedWhat = what;
			setTimeout(() => copiedWhat === what && (copiedWhat = ''), 2000);
		} catch {
			copiedWhat = '';
		}
	}

	// A scope something chosen needs can't be unticked.
	const needed = $derived(new Set(chosen.flatMap((s) => IMPLIES[s] ?? []).concat('projects:read')));
	function toggle(scope, on) {
		const next = new Set(chosen);
		if (on) {
			next.add(scope);
			for (const s of IMPLIES[scope] ?? []) next.add(s);
		} else {
			next.delete(scope);
		}
		chosen = [...next];
	}
	const staff = $derived(chosen.some((s) => STAFF.includes(s)));
	const dayChoices = $derived(data ? data.days.filter((d) => !staff || d <= data.staff_days) : []);
	$effect(() => {
		if (data && staff && days > data.staff_days) days = data.staff_days;
	});
	const groups = $derived(
		data ? GROUPS.map((g) => ({ ...g, scopes: g.scopes.filter((s) => data.scopes.includes(s)) })).filter((g) => g.scopes.length) : []
	);

	const live = $derived(data?.tokens.filter((t) => t.live) ?? []);
	const gone = $derived(data?.tokens.filter((t) => !t.live) ?? []);
</script>

<section class="card stack" id="assistants" aria-labelledby="assistants-title">
	<h2 id="assistants-title" class="setting">AI assistants</h2>
	<p class="small muted">
		Connect Claude Code, Codex, Cursor or another assistant that supports MCP, and it can create your projects from your code, fill in their details, and ship them
		when you say so. It can only do what you tick below, and it asks you before anything that spends tickets or can't be undone. It never sees anyone's email or
		address.
	</p>

	{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}

	{#if created}
		<div class="callout good stack-sm new-token" role="status">
			<b>“{created.name}” is ready. Copy it now: it won't be shown again.</b>
			<div class="tabs-row" role="group" aria-label="Your assistant">
				{#each Object.entries(CLIENTS) as [key, label]}
					<button type="button" aria-pressed={client === key} class="chip-btn" class:on={client === key} onclick={() => (client = key)}>{label}</button>
				{/each}
			</div>
			<pre><code>{setup[client]}</code></pre>
			<div class="row">
				<button type="button" class="btn primary small" onclick={() => copy('setup', setup[client])}>{copiedWhat === 'setup' ? 'Copied ✓' : 'Copy'}</button>
				<button type="button" class="btn ghost small" onclick={() => copy('token', created.token)}>{copiedWhat === 'token' ? 'Copied ✓' : 'Copy just the token'}</button>
				<button type="button" class="link-btn small" onclick={() => (created = null)}>Done</button>
			</div>
			<span class="small">Keep it like a password: don't paste it into a chat, a prompt or a repo. If it leaks, revoke it below. When it expires, your assistant stops working with Crossroads: make a new one here and add it again.</span>
		</div>
	{/if}

	{#if data}
		{#if live.length}
			<ul class="tokens">
				{#each live as token (token.id)}
					<li>
						<div class="who">
							<span class="tname">{token.name} <code>…{token.hint}</code></span>
							<span class="small muted">
								{token.scopes.map((s) => (SCOPE_LABELS[s] ?? s).replace(' (it asks you first)', '')).join(' · ')}
							</span>
							<span class="small muted">
								Made {date(token.created_at)} · {token.last_used_at ? `last used ${date(token.last_used_at)}` : 'not used yet'} · expires {date(token.expires_at)}
							</span>
						</div>
						<button type="button" class="btn danger small" onclick={() => revoke(token)}>Revoke</button>
					</li>
				{/each}
			</ul>
		{/if}

		{#if live.length < 5}
			<form class="stack-sm new" onsubmit={create}>
				<label class="field">
					<span>Connect an assistant</span>
					<input required maxlength="60" bind:value={name} placeholder="Which one, e.g. Claude Code on my laptop" />
				</label>
				{#each groups as group (group.title)}
					<fieldset class="perms">
						<legend class="small">{group.title}: it can</legend>
						{#if group.staff}
							<span class="small muted">As you, with your role. A token with any of these lasts {data.staff_days} days at most.</span>
						{/if}
						{#each group.scopes as scope (scope)}
							<label class="check small">
								<input
									type="checkbox"
									checked={chosen.includes(scope)}
									disabled={needed.has(scope)}
									onchange={(e) => toggle(scope, e.currentTarget.checked)}
								/>
								{SCOPE_LABELS[scope] ?? scope}
							</label>
						{/each}
					</fieldset>
				{/each}
				<div class="row">
					<label class="small">
						Lasts
						<select bind:value={days}>
							{#each dayChoices as d}<option value={d}>{d === 1 ? '1 day' : `${d} days`}</option>{/each}
						</select>
					</label>
					<button class="btn primary" disabled={creating || !name.trim()}>{creating ? 'Making…' : 'Make a token'}</button>
				</div>
			</form>
		{:else}
			<p class="small muted">That's 5 assistants, the most at once. Revoke one to connect another.</p>
		{/if}

		{#if gone.length}
			<details class="small muted">
				<summary>Revoked and expired ({gone.length})</summary>
				<ul class="gone">
					{#each gone as token (token.id)}
						<li>{token.name} <code>…{token.hint}</code>: {token.revoked_at ? `revoked ${date(token.revoked_at)}` : `expired ${date(token.expires_at)}`}</li>
					{/each}
				</ul>
			</details>
		{/if}
	{:else if !error}
		<p class="small muted">Loading…</p>
	{/if}
</section>

<style>
	.setting { font-size: 28px; font-weight: 400; margin: 0; }
	section p { margin: 0; }
	.tokens, .gone { display: grid; gap: 10px; margin: 0; padding: 0; list-style: none; }
	.tokens li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 8px 16px;
		padding: 12px 16px 12px 20px;
		background: var(--navy);
		border-radius: 12px;
	}
	.who { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
	.tname { font-size: 24px; overflow-wrap: anywhere; }
	.gone { padding-top: 8px; gap: 4px; }
	.perms { gap: 6px; }
	.perms legend { margin-bottom: 4px; }
	.new select { width: auto; margin-left: 6px; padding: 4px 10px; }
	.new-token b { font-weight: 400; font-size: 24px; }
	.tabs-row { display: flex; flex-wrap: wrap; gap: 8px; }
	.chip-btn {
		padding: 2px 14px;
		font: inherit;
		font-size: 20px;
		color: var(--text);
		background: rgb(0 0 0 / 0.35);
		border: 0;
		border-radius: 999px;
		box-shadow: inset 0 0 0 2px var(--head);
		cursor: pointer;
	}
	.chip-btn.on { background: var(--head); }
	pre {
		margin: 0;
		padding: 12px 16px;
		overflow-x: auto;
		background: var(--deepest);
		border-radius: 10px;
	}
	pre code { padding: 0; background: none; font-size: 16px; white-space: pre; }
</style>
