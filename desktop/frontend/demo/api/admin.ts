// The pages of the administration. They are to be read: what would change them says that it
// is not part of the demo.

import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import { iso } from "../world/time";
import { projectOf } from "../world/world";
import { INDEX_KEY } from "./marketplace";
import { PERMISSIONS, ROLES } from "./permissions";
import { STARTED } from "./project";
import { P, type Routes, notFound } from "./server";

const role = ({ slug, name, description }: (typeof ROLES)[number]): api.RoleDTO => ({ slug, name, description, is_builtin: true, is_global: true, is_project: true, created_at: iso(STARTED), updated_at: iso(STARTED) });
const choices = (): { roles: api.RoleChoice[] } => ({ roles: ROLES.map(({ slug, name, description }) => ({ slug, name, description, assignable: true })) });
/** Somebody is an administrator of the server, the others only have a role in the project. */
const everywhere = (r: string) => (r === "admin" ? r : "viewer");

const users = (): api.UserListing[] => world.people.map((p) => ({ id: p.id, username: p.name, role: everywhere(p.role), other_projects: 0, projects: world.projects.filter((x) => x.people.includes(p)).map(({ id, name }) => ({ id, name, role: p.role })) }));

/** The visitor turned port forwarding on, and keeps recordings for a quarter. */
const CHANGED: Record<string, unknown> = { "tunnels.enabled": true, "recordings.retention_days": 90 };

async function settings(): Promise<{ settings: api.SettingDescriptor[] }> {
    const all = (await import("./catalog/settings.json")).default as Omit<api.SettingDescriptor, "effective" | "source">[];
    return { settings: all.map((s) => (s.key in CHANGED ? { ...s, db: CHANGED[s.key], effective: CHANGED[s.key], source: "db" } : { ...s, effective: s.default, source: "default" })) };
}

export const adminRoutes: Routes = {
    "GET /api/v1/users": () => ({ users: users() }),
    "GET /api/v1/users/roles": choices,
    [`GET ${P}/roles`]: choices,
    [`GET ${P}/members`]: ({ at }) => ({ members: projectOf(at.project).people.map((p): api.MemberResponse => ({ user_id: p.id, username: p.name, role: p.role })) }),
    "GET /api/v1/admin/permissions": () => ({ permissions: PERMISSIONS }),
    "GET /api/v1/admin/roles": () => ({ roles: ROLES.map(role) }),
    "GET /api/v1/admin/roles/:role": ({ at }) => {
        const found = ROLES.find((r) => r.slug === at.role);
        if (!found) throw notFound("role");
        return { ...role(found), permissions: found.permissions };
    },
    "GET /api/v1/admin/settings": settings,
    "GET /api/v1/plugins/publishers": (): { publishers: api.PluginPublisherView[] } => ({
        publishers: [
            { key_id: "5C9C41AD529D87AC", name: "Platypus", pubkey: "RWT2xBw2Z+4g+0/yV1fZ1ZS+g7n4wUqs2k1q8Z5W/QomyMfyDJIhv43V", status: "system" },
            { key_id: INDEX_KEY, name: world.index.author, pubkey: "", status: "marketplace", marketplace_plugins: world.index.plugins.map((p) => p.id) },
        ],
    }),
};
