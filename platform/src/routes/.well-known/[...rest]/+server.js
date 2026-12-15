// MCP clients that get a 401 from /api/mcp look here for OAuth metadata
// (oauth-protected-resource, oauth-authorization-server). Crossroads has no
// OAuth yet (planning/MCP.md): a plain JSON 404, rather than the app's page,
// lets them show the server's own message about access tokens.
import { json } from '@sveltejs/kit';

export const prerender = false;

export function GET() {
	return json({ error: 'Crossroads uses access tokens, made in Settings, not OAuth.' }, { status: 404 });
}
