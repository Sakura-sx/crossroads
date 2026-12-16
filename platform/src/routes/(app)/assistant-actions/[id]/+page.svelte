<script>
	// Something a staff member's AI assistant asked to do, which only happens
	// if they approve it here (GET/POST /api/assistant-actions/{id}; see
	// backend/api/assistant_actions.go). The assistant can't approve it for
	// them: this page works with the session cookie, never an access token.
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api } from '#lib/api.js';
	import { refresh } from '#lib/session.svelte.js';

	let action = $state(null);
	let error = $state('');
	let busy = $state('');
	let now = $state(Date.now());

	onMount(() => {
		load();
		const timer = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(timer);
	});

	async function load() {
		try {
			action = await api('GET', `/assistant-actions/${encodeURIComponent(page.params.id)}`);
		} catch (e) {
			error = e.message;
		}
	}

	async function decide(what) {
		error = '';
		busy = what;
		try {
			const name = action.user_name;
			action = { ...(await api('POST', `/assistant-actions/${action.id}/${what}`)), user_name: name };
			if (what === 'approve') await refresh(); // it may have changed their tickets or role
		} catch (e) {
			error = e.message;
			await load();
		} finally {
			busy = '';
		}
	}

	const left = $derived(action ? Math.max(0, Math.round((new Date(action.expires_at).getTime() - now) / 1000)) : 0);
	const status = $derived(action?.status === 'pending' && left === 0 ? 'expired' : action?.status);
	const args = $derived(action ? Object.entries(action.arguments ?? {}) : []);
	const failed = $derived(action?.result_status >= 400);
	// An argument as it will be sent. Line breaks, other control characters
	// and invisible or direction-changing ones are shown escaped, so text an
	// assistant wrote can't pass itself off as another line here or reorder
	// what's shown.
	const invisible = /[\u007f-\u009f\u00ad\u061c\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufeff]/g;
	const escape = (s) => s.replace(invisible, (c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, '0')}`);
	const show = (v) => escape(typeof v === 'string' && !/[\u0000-\u001f]/.test(v) ? v : JSON.stringify(v, null, 2));
	const clock = (s) => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
</script>

<div class="stack-lg narrow">
	<div class="page-head"><h1>Your assistant is asking</h1></div>
	{#if error}<p class="callout warn" role="alert">{error}</p>{/if}
	{#if action}
		<section class="card stack">
			<div class="stack-sm">
				<h2>{action.title}</h2>
				{#if action.description}<p class="small muted">{action.description}</p>{/if}
				<p class="small muted">Asked by the assistant using your access token “{action.token_name}”, {new Date(action.created_at).toLocaleString()}.</p>
			</div>
			{#if args.length}
				<dl class="args">
					{#each args as [key, value] (key)}
						<dt>{key}</dt>
						<dd><pre>{show(value)}{#if key === 'user_id' && action.user_name}<span class="who"> ({action.user_name})</span>{/if}</pre></dd>
					{/each}
				</dl>
			{:else}
				<p class="small muted">No details: it does just what it says.</p>
			{/if}

			{#if status === 'pending'}
				<p class="small">
					Nothing has happened yet. Check that this is what you asked for: approving it does it as you, and it's in the audit log as yours.
					It expires in {clock(left)}.
				</p>
				<div class="row">
					<button class="btn primary" disabled={busy !== ''} onclick={() => decide('approve')}>{busy === 'approve' ? 'Doing it…' : 'Approve'}</button>
					<button class="btn ghost" disabled={busy !== ''} onclick={() => decide('decline')}>{busy === 'decline' ? 'Declining…' : 'Decline'}</button>
				</div>
			{:else if status === 'expired'}
				<p class="callout warn">This expired without being approved, so nothing happened. Ask your assistant again if you still want it.</p>
			{:else if status === 'declined'}
				<p class="callout">You declined this. Nothing happened.</p>
			{:else if status === 'running'}
				<p class="callout">It's being done now.</p>
			{:else if failed}
				<p class="callout warn" role="alert">You approved it, but it didn't work: {action.result?.error ?? 'something went wrong.'}</p>
			{:else}
				<p class="callout good" role="status">Done. Your assistant can see how it went.</p>
				{#if action.result}
					<details>
						<summary class="small">What it answered</summary>
						<pre>{show(action.result)}</pre>
					</details>
				{/if}
			{/if}
		</section>
	{:else if !error}
		<p class="muted">Loading…</p>
	{/if}
</div>

<style>
	h2 { margin: 0; }
	p { margin: 0; }
	.args { display: grid; grid-template-columns: max-content 1fr; gap: 0.4rem 1rem; margin: 0; }
	.args dt { font-weight: 600; }
	.args dd { margin: 0; min-width: 0; }
	.who { font-family: inherit; font-weight: 600; }
	pre { margin: 0; white-space: pre-wrap; word-break: break-word; font-size: 0.9em; }
	details pre { margin-top: 0.5rem; max-height: 24rem; overflow: auto; }
</style>
