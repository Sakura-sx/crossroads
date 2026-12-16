<script>
	// Settings → AI assistants: the access tokens a person's own assistant
	// connects to the Crossroads MCP server with (backend/api/assistant.go).
	// One button opens a short connect flow: which assistant, what it can do
	// (a preset, or pick exactly), how long. Then the command to add it, with
	// the new token in it, shown once; after that only its last four
	// characters are known.
	import { onMount } from 'svelte';
	import { api, get } from './api.js';
	import { date } from './format.js';

	const SCOPE_LABELS = {
		'projects:read': 'See your projects and Hackatime',
		'projects:write': 'Create and edit projects',
		'projects:ship': 'Ship projects',
		'account:read': 'See your tickets, orders, boxes, stamps and the shop',
		'account:write': 'Change your profile, votes and stamps',
		'shop:buy': 'Spend tickets and open boxes',
		'review:read': 'See the review queues and ships',
		'review:write': 'Claim ships and record review decisions',
		'admin:read': 'See the admin pages: people, orders, stats, pay',
		'admin:write': 'Change things as an admin',
		'admin:payouts': 'Send money: HCB grants and reviewer pay',
		superadmin: 'Read the audit log and write announcements'
	};
	const GROUPS = [
		{ title: 'Projects', scopes: ['projects:read', 'projects:write', 'projects:ship'] },
		{ title: 'Account', scopes: ['account:read', 'account:write', 'shop:buy'] },
		{ title: 'Your role', scopes: ['review:read', 'review:write', 'admin:read', 'admin:write', 'admin:payouts', 'superadmin'] }
	];
	// What each scope needs (auth.ScopeImplies).
	const IMPLIES = {
		'projects:ship': ['projects:write'],
		'account:write': ['account:read'],
		'shop:buy': ['account:read'],
		'review:write': ['review:read'],
		'admin:write': ['admin:read'],
		'admin:payouts': ['admin:read']
	};
	const STAFF = GROUPS[2].scopes;
	const PROJECTS = GROUPS[0].scopes;
	const ACCOUNT = [...PROJECTS, ...GROUPS[1].scopes];

	const CLIENTS = { claude: 'Claude Code', codex: 'Codex', vscode: 'VS Code', json: 'Cursor and others' };

	let data = $state(null); // { tokens, mcp_url, scopes (the ones this person can give), days, staff_days }
	let error = $state('');
	let open = $state(false); // the connect flow
	let client = $state('claude');
	let preset = $state('projects');
	let custom = $state(['projects:read', 'projects:write']);
	let days = $state(30);
	let creating = $state(false);
	let created = $state(null); // the new token, shown once
	let copied = $state(false);

	async function load() {
		try {
			data = await get('/access-tokens');
		} catch (e) {
			error = e.message;
		}
	}
	onMount(load);

	// The presets this person can give; "everything" only when their role adds something.
	const presets = $derived.by(() => {
		if (!data) return [];
		const can = (list) => list.filter((s) => data.scopes.includes(s));
		const out = [
			{ key: 'projects', title: 'Projects', text: 'Create, fill in and ship your projects', scopes: can(PROJECTS) },
			{ key: 'account', title: 'Projects and account', text: 'Also your tickets, shop, boxes and profile', scopes: can(ACCOUNT) }
		];
		if (data.scopes.some((s) => STAFF.includes(s))) {
			out.push({ key: 'all', title: 'Everything', text: `Also your staff role. Lasts ${data.staff_days} days at most`, scopes: [...data.scopes] });
		}
		out.push({ key: 'custom', title: 'Pick exactly', text: 'Choose each permission' });
		return out;
	});
	const chosen = $derived(preset === 'custom' ? custom : (presets.find((p) => p.key === preset)?.scopes ?? []));

	// A scope something chosen needs can't be unticked.
	const needed = $derived(new Set(custom.flatMap((s) => IMPLIES[s] ?? []).concat('projects:read')));
	function toggle(scope, on) {
		const next = new Set(custom);
		if (on) {
			next.add(scope);
			for (const s of IMPLIES[scope] ?? []) next.add(s);
		} else {
			next.delete(scope);
		}
		custom = [...next];
	}
	const groups = $derived(
		data ? GROUPS.map((g) => ({ ...g, scopes: g.scopes.filter((s) => data.scopes.includes(s)) })).filter((g) => g.scopes.length) : []
	);

	const staff = $derived(chosen.some((s) => STAFF.includes(s)));
	const dayChoices = $derived(data ? data.days.filter((d) => !staff || d <= data.staff_days) : []);
	$effect(() => {
		if (data && staff && days > data.staff_days) days = data.staff_days;
	});

	const live = $derived(data?.tokens.filter((t) => t.live) ?? []);
	const gone = $derived(data?.tokens.filter((t) => !t.live) ?? []);

	// Named after the assistant; a second one of the same kind gets a number.
	function tokenName() {
		const base = CLIENTS[client];
		const taken = new Set(live.map((t) => t.name));
		if (!taken.has(base)) return base;
		for (let n = 2; ; n++) if (!taken.has(`${base} ${n}`)) return `${base} ${n}`;
	}

	async function connect(e) {
		e.preventDefault();
		error = '';
		creating = true;
		try {
			const token = await api('POST', '/access-tokens', { name: tokenName(), scopes: chosen, expires_in_days: days });
			created = { ...token, client };
			open = false;
			await load();
		} catch (err) {
			error = err.message;
		} finally {
			creating = false;
		}
	}

	function start() {
		created = null;
		error = '';
		preset = 'projects';
		custom = ['projects:read', 'projects:write'];
		days = data?.days.includes(30) ? 30 : (data?.days.at(-1) ?? 30);
		open = true;
	}

	async function revoke(token) {
		if (!confirm(`Disconnect "${token.name}"? It stops working with Crossroads right away.`)) return;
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
	const where = { claude: 'Run this in a terminal:', codex: 'Run this in a terminal:', vscode: 'Add this to VS Code:', json: "Add this to your assistant's MCP settings:" };

	async function copy() {
		try {
			await navigator.clipboard.writeText(setup[created.client]);
			copied = true;
			setTimeout(() => (copied = false), 2000);
		} catch {
			copied = false;
		}
	}

	function summary(scopes) {
		const has = (s) => scopes.includes(s);
		const parts = [has('projects:write') ? 'Projects' : 'Sees projects'];
		if (has('account:read')) parts.push('account');
		if (scopes.some((s) => STAFF.includes(s))) parts.push('staff');
		return parts.join(', ');
	}
</script>

<section class="card stack" id="assistants" aria-labelledby="assistants-title">
	<div class="head">
		<div class="stack-sm">
			<h2 id="assistants-title" class="setting">AI assistants</h2>
			<p class="small muted">Let Claude Code, Codex, Cursor or another MCP assistant make and ship your projects from your code.</p>
		</div>
		{#if data && !open && !created && live.length < 5}
			<button type="button" class="btn primary" onclick={start}>Connect an assistant</button>
		{/if}
	</div>

	{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}

	{#if open && data}
		<form class="flow" onsubmit={connect}>
			<fieldset>
				<legend>Which assistant?</legend>
				<div class="chips">
					{#each Object.entries(CLIENTS) as [key, label]}
						<label class="chip" class:on={client === key}>
							<input type="radio" name="client" value={key} bind:group={client} />
							{label}
						</label>
					{/each}
				</div>
			</fieldset>

			<fieldset>
				<legend>What can it do?</legend>
				<div class="presets">
					{#each presets as p (p.key)}
						<label class="preset" class:on={preset === p.key}>
							<input type="radio" name="preset" value={p.key} bind:group={preset} />
							<b>{p.title}</b>
							<span>{p.text}</span>
						</label>
					{/each}
				</div>
				{#if preset === 'custom'}
					<div class="perms">
						{#each groups as group (group.title)}
							<div class="group">
								<span class="gtitle">{group.title}</span>
								{#each group.scopes as scope (scope)}
									<label class="check small">
										<input type="checkbox" checked={custom.includes(scope)} disabled={needed.has(scope)} onchange={(e) => toggle(scope, e.currentTarget.checked)} />
										{SCOPE_LABELS[scope]}
									</label>
								{/each}
							</div>
						{/each}
					</div>
				{/if}
			</fieldset>

			<p class="small muted fine">It asks you before it ships, spends tickets or does anything that can't be undone. It never sees anyone's email or address.</p>

			<div class="row end">
				<label class="small lasts">
					Lasts
					<select bind:value={days}>
						{#each dayChoices as d}<option value={d}>{d === 1 ? '1 day' : `${d} days`}</option>{/each}
					</select>
				</label>
				<span class="grow"></span>
				<button type="button" class="link-btn small" onclick={() => (open = false)}>Cancel</button>
				<button class="btn primary" disabled={creating}>{creating ? 'Connecting…' : 'Connect'}</button>
			</div>
		</form>
	{/if}

	{#if created}
		<div class="flow done" role="status">
			<b>{where[created.client]}</b>
			<pre><code>{setup[created.client]}</code></pre>
			<div class="row">
				<button type="button" class="btn primary small" onclick={copy}>{copied ? 'Copied ✓' : 'Copy'}</button>
				<button type="button" class="link-btn small" onclick={() => (created = null)}>Done</button>
			</div>
			<span class="small muted">This has your key in it and won't be shown again. Keep it out of chats and repos.</span>
		</div>
	{/if}

	{#if data}
		{#if live.length}
			<ul class="tokens">
				{#each live as token (token.id)}
					<li>
						<div class="who">
							<span class="tname">{token.name}</span>
							<span class="small muted">
								{summary(token.scopes)} · {token.last_used_at ? `used ${date(token.last_used_at)}` : 'not used yet'} · until {date(token.expires_at)}
							</span>
						</div>
						<button type="button" class="link-btn small danger" onclick={() => revoke(token)}>Disconnect</button>
					</li>
				{/each}
			</ul>
		{/if}
		{#if live.length >= 5 && !created}
			<p class="small muted">That's 5 assistants, the most at once. Disconnect one to connect another.</p>
		{/if}
		{#if gone.length}
			<details class="small muted">
				<summary>Disconnected and expired ({gone.length})</summary>
				<ul class="gone">
					{#each gone as token (token.id)}
						<li>{token.name} <code>…{token.hint}</code>: {token.revoked_at ? `disconnected ${date(token.revoked_at)}` : `expired ${date(token.expires_at)}`}</li>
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
	.head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px 20px; }
	.head .stack-sm { flex: 1 1 320px; }

	.flow {
		display: flex;
		flex-direction: column;
		gap: 18px;
		padding: 20px 22px;
		background: var(--navy);
		border-radius: 14px;
	}
	.flow fieldset { display: flex; flex-direction: column; gap: 10px; margin: 0; padding: 0; border: 0; }
	.flow legend { padding: 0; margin-bottom: 10px; font-size: 22px; }

	/* Radios that look like chips and cards; the input stays for keyboards and screen readers. */
	.chip input, .preset input { position: absolute; opacity: 0; pointer-events: none; }
	.chips { display: flex; flex-wrap: wrap; gap: 8px; }
	.chip {
		position: relative;
		padding: 4px 16px;
		font-size: 20px;
		background: rgb(0 0 0 / 0.3);
		border-radius: 999px;
		box-shadow: inset 0 0 0 2px rgb(255 255 255 / 0.18);
		cursor: pointer;
	}
	.presets { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; }
	.preset {
		position: relative;
		display: flex;
		flex-direction: column;
		gap: 2px;
		padding: 12px 16px;
		background: rgb(0 0 0 / 0.3);
		border-radius: 12px;
		box-shadow: inset 0 0 0 2px rgb(255 255 255 / 0.18);
		cursor: pointer;
	}
	.preset b { font-weight: 400; font-size: 21px; }
	.preset span { font-size: 17px; line-height: 1.3; color: var(--muted); }
	.chip.on, .preset.on { background: rgb(0 0 0 / 0.45); box-shadow: inset 0 0 0 2px var(--text); }
	.chip:has(input:focus-visible), .preset:has(input:focus-visible) { outline: 2px solid var(--text); outline-offset: 2px; }

	.perms { display: grid; gap: 14px; padding-top: 6px; }
	.group { display: flex; flex-direction: column; gap: 4px; }
	.gtitle { font-size: 17px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.06em; }

	.fine { font-size: 17px; }
	.end { gap: 12px 16px; }
	.grow { flex: 1; }
	.lasts select { width: auto; margin-left: 6px; padding: 4px 10px; }

	.done b { font-weight: 400; font-size: 22px; }
	pre { margin: 0; padding: 12px 16px; overflow-x: auto; background: var(--deepest); border-radius: 10px; }
	pre code { padding: 0; background: none; font-size: 16px; white-space: pre; }

	.tokens, .gone { display: grid; gap: 8px; margin: 0; padding: 0; list-style: none; }
	.tokens li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 6px 16px;
		padding: 10px 16px 10px 20px;
		background: var(--navy);
		border-radius: 12px;
	}
	.who { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
	.tname { font-size: 22px; overflow-wrap: anywhere; }
	.danger { color: var(--danger); }
	.gone { padding-top: 8px; gap: 4px; }
</style>
