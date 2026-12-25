// Roles and tokens as documents: what one says, what is wrong with it and what it would change.

import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import { tokenDocument, tokenOf } from "./account_tokens";
import { type Document, ROLES, permissionsOf } from "./permissions";
import { type Call, type Routes, notFound } from "./server";

type Role = (typeof ROLES)[number];

const ANYWHERE = ["anywhere"];
const listed = (one: "all" | string[] | undefined): string[] => (one === undefined || one === "all" ? (one ? [one] : []) : one);
const less = (all: string[], those: string[]) => all.filter((x) => !those.includes(x)).sort();

export function roleOf(slug = ""): Role {
    const found = ROLES.find((r) => r.slug === slug);
    if (!found) throw notFound("role");
    return found;
}

export const roleDocument = ({ slug, name, description, permissions }: Role): Document => ({ version: 1, kind: "role", slug, name, description, is_global: true, is_project: true, permissions });

const missing = (value: string): api.DocProblem => ({ path: "", code: "missing", value, message: `"${value}" is missing` });

function problemsOf(doc: Document, kind: string): api.DocProblem[] {
    const needed = ["version", "kind", ...(kind === "role" ? ["slug"] : []), "name", ...(kind === "token" ? ["projects"] : []), "permissions"];
    const unknown = permissionsOf(doc.permissions).unknown.map((value): api.DocProblem => ({ path: `/permissions/${doc.permissions!.indexOf(value)}`, code: "unknown_permission", value, message: `there is no permission "${value}"` }));
    const nowhere = kind === "role" && !doc.is_global && !doc.is_project;
    return [
        ...needed.filter((name) => doc[name] === undefined || doc[name] === "").map(missing), ...unknown,
        ...(nowhere ? [{ path: "", code: "nowhere", message: "the role must be for the server or for projects" }] : []),
    ];
}

async function check({ query, body }: Call): Promise<api.AccessCheckJSON> {
    const [role, token] = [query.get("role"), query.get("token")];
    const kind = role || query.get("kind") === "role" ? "role" : "token";
    const before = role ? roleDocument(roleOf(role)) : token ? tokenDocument(tokenOf(token)) : {};
    const seen = { warnings: [], seen_address: world.visitor.ip, seen_range: world.visitor.ip };
    let doc: Document;
    try {
        doc = JSON.parse(await new Response(body).text()) as Document;
    } catch (e) {
        const problem = { path: "", line: 1, code: "syntax", message: e instanceof Error ? e.message : "not JSON" };
        return { ...seen, problems: [problem], added: [], removed: [], projects_added: [], projects_removed: [], addresses_added: [], addresses_removed: [] };
    }
    const isNew = !role && !token;
    const reach = (d: Document, nothing = false) => ({ permissions: permissionsOf(d.permissions).known, projects: listed(d.projects), addresses: kind === "role" || nothing ? [] : (d.addresses ?? ANYWHERE) });
    const [now, then] = [reach(doc), reach(before, isNew)];
    return {
        ...seen, problems: problemsOf(doc, kind), added: less(now.permissions, then.permissions), removed: less(then.permissions, now.permissions), projects_added: less(now.projects, then.projects), projects_removed: less(then.projects, now.projects),
        addresses_added: less(now.addresses, then.addresses), addresses_removed: less(then.addresses, now.addresses),
    };
}

export const accessRoutes: Routes = {
    "GET /api/v1/access/levels": () => import("./catalog/levels.json").then((m) => m.default),
    "POST /api/v1/access/check": check,
};
