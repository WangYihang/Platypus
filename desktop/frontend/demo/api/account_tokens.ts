import type * as api from "@/lib/api/schema.gen";

import { ADA } from "../world/people";
import { DAY, HOUR, MINUTE, ago, iso, now } from "../world/time";
import { HELD, PERMISSIONS } from "./permissions";
import { type Routes, notFound, SERVER } from "./server";

/** What the server lets a program do that speaks for somebody: to run a command had to be allowed. */
const MCP: [slug: string, setting?: string, on?: boolean][] = [
    ["hosts:read"], ["files:read"], ["hosts:exec", "--mcp-allow-exec", true], ["inventory:read"], ["inventory:history"], ["rpc:invoke", "--mcp-allow-actions"], ["inventory:refresh", "--mcp-allow-actions"], ["plugins:read"], ["inventory:secrets", "--mcp-allow-secret-values"],
];
const READ = MCP.filter(([, setting]) => !setting).map(([slug]) => slug);

const setup = (): api.McpInfoResponse => ({
    enabled: true, url: SERVER, settings: { exec: true, actions: false, secret_values: false },
    permissions: MCP.map(([slug, setting, on = !setting]) => ({ ...PERMISSIONS.find((p) => p.slug === slug)!, held: HELD.includes(slug), on, setting })),
    presets: [{ id: "look", scopes: ["hosts:read"] }, { id: "read", scopes: READ }, { id: "run", scopes: [...READ, "hosts:exec"] }],
});

const token = (n: number, name: string, scopes: string[], made: number, days: number, more: Partial<api.AccountPATListItem> = {}): api.AccountPATListItem => ({ token_id: `pat-${n}`, name, scopes, created_at: iso(made), expires_at: iso(made + days * DAY), revoked: false, ...more });
const used = (at: number) => ({ last_used_at: iso(at), last_used_ip: ADA.ip });

const tokens: api.AccountPATListItem[] = [
    token(3, "Assistant on the laptop", READ, ago(23 * DAY + 4 * HOUR + 917), 90, { mcp_client: "assistant/1.8.2", ...used(ago(2 * HOUR + 11 * MINUTE)) }),
    token(2, "Weekly list of the hosts", ["hosts:read"], ago(102 * DAY + 7 * HOUR + 2114), 365, used(ago(3 * DAY + 9 * HOUR))),
    token(1, "Assistant, first try", ["hosts:read"], ago(31 * DAY + 2 * HOUR + 433), 7, { mcp_client: "assistant/1.7.0", ...used(ago(30 * DAY + 5 * HOUR)), revoked: true, revoked_at: iso(ago(23 * DAY + 4 * HOUR + 1204)) }),
];

function tokenOf(id = "") {
    const found = tokens.find((t) => t.token_id === id);
    if (!found) throw notFound("token");
    return found;
}

export const accountTokenRoutes: Routes = {
    "GET /api/v1/account/mcp": setup,
    "GET /api/v1/account/pat": ({ query }) => ({ tokens: tokens.filter((t) => !t.revoked || query.get("include_revoked") === "true") }),
    "GET /api/v1/account/pat/:token": ({ at }) => tokenOf(at.token),
    "POST /api/v1/account/pat": async (c): Promise<api.IssueAccountPATResponse> => {
        const { name, scopes = HELD, ttl_seconds: ttl = HOUR, mcp, description } = await c.json<api.IssueAccountPATRequest>();
        const made = token(tokens.length + 1, name, scopes, now(), ttl / DAY, { description, ...(mcp && { mcp_client: "" }) });
        tokens.unshift(made);
        return { ...made, token: "pat_this-token-is-only-in-the-demo" };
    },
    "DELETE /api/v1/account/pat/:token": ({ at }) => {
        Object.assign(tokenOf(at.token), { revoked: true, revoked_at: iso(now()) });
        return undefined;
    },
};
