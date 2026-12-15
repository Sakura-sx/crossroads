<script>
	// "Let your AI assistant do it": copies a prompt (backend/api/assistant.go)
	// that has the person's own assistant, working in their repo, create the
	// project on Crossroads (kind "create_project") or get it ready and ship it
	// ("ship_project") through the Crossroads MCP server. The prompt never has
	// a token in it; if they haven't connected an assistant yet, this says
	// where to.
	import { get } from './api.js';

	let { kind, projectId = null, compact = false } = $props();

	let copied = $state(false);
	let busy = $state(false);
	let error = $state('');
	let prompt = $state(null); // { prompt, connected }, once asked for
	let fallback = $state(false); // the clipboard refused: show the text to copy by hand

	const path = $derived(`/assistant-prompts/${kind}${projectId ? `?project=${projectId}` : ''}`);

	async function copy() {
		busy = true;
		error = '';
		copied = false;
		try {
			prompt = await get(path);
			try {
				await navigator.clipboard.writeText(prompt.prompt);
				copied = true;
				fallback = false;
			} catch {
				fallback = true;
			}
		} catch (e) {
			error = e.message;
		} finally {
			busy = false;
		}
	}

	const what = $derived(kind === 'ship_project' ? 'get it ready and ship it' : 'fill this in from your repo');
</script>

<div class="assistant" class:compact>
	<div class="text">
		<b>Using an AI assistant?</b>
		<span>Copy a prompt into Claude Code, Codex, Cursor or another assistant that's open in your project's folder, and it can {what}. It asks you before it saves{kind === 'ship_project' ? ' or ships' : ''} anything.</span>
	</div>
	<button type="button" class="btn ghost" disabled={busy} onclick={copy}>{busy ? 'Copying…' : copied ? 'Copied ✓' : 'Copy prompt'}</button>
	{#if prompt && !prompt.connected}
		<p class="callout info small" role="status">
			<span>Your assistant needs to be connected to Crossroads first, once. <a href="/settings#assistants">Connect it in Settings</a>, then paste the prompt.</span>
		</p>
	{/if}
	{#if fallback && prompt}
		<label class="manual">
			<span class="small">Your browser didn't let us copy it. Select it all and copy it here:</span>
			<textarea readonly rows="6" onfocus={(e) => e.currentTarget.select()}>{prompt.prompt}</textarea>
		</label>
	{/if}
	{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
</div>

<style>
	.assistant {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 12px 20px;
		padding: 16px 16px 16px 28px;
		background: var(--row-bg);
		border-radius: var(--radius);
	}
	.text { display: flex; flex-direction: column; gap: 2px; font-size: 22px; }
	.text b { font-weight: 400; font-size: 26px; }
	.text span { color: var(--muted); }
	.assistant > :not(.text, .btn) { grid-column: 1 / -1; margin: 0; }
	.manual { display: flex; flex-direction: column; gap: 6px; }
	.manual textarea { font-family: ui-monospace, monospace; font-size: 16px; }
	/* Inside the project page's Ship it panel: no card of its own. */
	.compact { padding: 14px 0 0; margin-top: 4px; background: none; border-radius: 0; border-top: 1px solid rgb(255 255 255 / 0.18); }
	.compact .text { font-size: 20px; }
	.compact .text b { font-size: 22px; }
	@media (max-width: 620px) {
		.assistant { grid-template-columns: 1fr; padding-left: 18px; }
		.compact { padding-left: 0; }
	}
</style>
