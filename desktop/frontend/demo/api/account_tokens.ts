import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import { DAY, HOUR, MINUTE, ago, iso, now } from "../world/time";
import { type Document, HELD, PERMISSIONS, permissionsOf } from "./permissions";
import { type Call, type Routes, notFound, SERVER } from "./server";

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

const token = (n: number, name: string, scopes: string[], made: number, days: number, more: Partial<api.AccountPATListItem> = {}): api.AccountPATListItem => ({ token_id: `pat-${n}`, name, scopes, created_at: iso(made), expires_at: iso(made + days * DAY), revoked: false, all_projects: true, scopes_enforced: true, ...more });
const used = (at: number) => ({ last_used_at: iso(at), last_used_ip: world.visitor.ip });

const tokens: api.AccountPATListItem[] = [
    token(3, world.tokens[0], READ, ago(23 * DAY + 4 * HOUR + 917), 90, { mcp_client: "assistant/1.8.2", ...used(ago(2 * HOUR + 11 * MINUTE)) }),
    token(2, world.tokens[1], ["hosts:read"], ago(102 * DAY + 7 * HOUR + 2114), 365, used(ago(3 * DAY + 9 * HOUR))),
    token(1, world.tokens[2], ["hosts:read"], ago(31 * DAY + 2 * HOUR + 433), 7, { mcp_client: "assistant/1.7.0", ...used(ago(30 * DAY + 5 * HOUR)), revoked: true, revoked_at: iso(ago(23 * DAY + 4 * HOUR + 1204)) }),
];

export function tokenOf(id = "") {
    const found = tokens.find((t) => t.token_id === id);
    if (!found) throw notFound("token");
    return found;
}

export const tokenDocument = ({ name, description, scopes, projects, addresses }: api.AccountPATListItem): Document => ({
    version: 1, kind: "token", name, ...(description && { description }), projects: projects ?? "all", ...(addresses && { addresses }), permissions: scopes,
});

type Asked = Pick<api.AccountPATListItem, "name" | "description" | "scopes" | "projects" | "all_projects" | "addresses">;
const readToken = ({ name, description, permissions, projects, addresses }: Document): Asked => ({
    name: String(name), description: description as string | undefined, scopes: permissionsOf(permissions).known, all_projects: projects === "all", ...(Array.isArray(projects) && { projects }), addresses,
});

/** One is asked for as a document, or for an assistant by what it may do. */
async function issue({ json }: Call): Promise<api.IssueAccountPATResponse> {
    const body = await json<Document & api.IssueAccountPATRequest>();
    const { name, scopes = HELD, ttl_seconds: ttl = HOUR, mcp, description } = body;
    const asked = body.kind === "token" ? readToken(body) : { description, scopes };
    const days = body.kind === "token" ? ((body.expires_in_days as number | undefined) ?? 90) : ttl / DAY;
    const made = token(tokens.length + 1, name, asked.scopes, now(), days, { ...asked, ...(mcp && { mcp_client: "" }) });
    tokens.unshift(made);
    return { ...made, token: "pat_this-token-is-only-in-the-demo" };
}

export const accountTokenRoutes: Routes = {
    "GET /api/v1/account/permissions": () => ({ permissions: HELD }),
    "GET /api/v1/account/mcp": setup,
    "GET /api/v1/account/pat": ({ query }) => ({ tokens: tokens.filter((t) => !t.revoked || query.get("include_revoked") === "true") }),
    "GET /api/v1/account/pat/:token": ({ at }): api.AccountPATDetail => ({ ...tokenOf(at.token), document: tokenDocument(tokenOf(at.token)) }),
    "PUT /api/v1/account/pat/:token": async ({ at, json }) => {
        const changed = Object.assign(tokenOf(at.token), readToken(await json<Document>()));
        return { ...changed, document: tokenDocument(changed) } satisfies api.AccountPATDetail;
    },
    "POST /api/v1/account/pat": issue,
    "DELETE /api/v1/account/pat/:token": ({ at }) => {
        Object.assign(tokenOf(at.token), { revoked: true, revoked_at: iso(now()) });
        return undefined;
    },
};
