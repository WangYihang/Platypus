// The pages of the administration. They are to be read: what would change them says that it
// is not part of the demo.

import type * as api from "@/lib/api/schema.gen";

import { world } from "../world/current";
import { GB, MB, iso } from "../world/time";
import { projectOf } from "../world/world";
import { INDEX_KEY } from "./marketplace";
import { PERMISSIONS, ROLES } from "./permissions";
import { VERSION } from "./about";
import { roleDocument, roleOf } from "./access";
import { STARTED } from "./project";
import { P, type Routes } from "./server";

const role = ({ slug, name, description }: (typeof ROLES)[number]): api.RoleDTO => ({ slug, name, description, is_builtin: true, is_global: true, is_project: true, created_at: iso(STARTED), updated_at: iso(STARTED) });
const choices = (): { roles: api.RoleChoice[] } => ({ roles: ROLES.map(({ slug, name, description, permissions }) => ({ slug, name, description, assignable: true, displays: ["projects:settings", "hosts:read"].every((p) => permissions.includes(p)), enrolls: permissions.includes("hosts:enroll") })) });
/** Somebody is an administrator of the server, the others only have a role in the project. */
const everywhere = (r: string) => (r === "admin" ? r : "viewer");

const users = (): api.UserListing[] => world.people.map((p) => ({ id: p.id, username: p.name, role: everywhere(p.role), second_factor: false, passkeys: 0, other_projects: 0, projects: world.projects.filter((x) => x.people.includes(p)).map(({ id, name }) => ({ id, name, role: p.role })) }));

/** The visitor turned port forwarding and the comparison with known vulnerabilities on, and keeps recordings for a quarter. */
const CHANGED: Record<string, unknown> = { "tunnels.enabled": true, "recordings.retention_days": 90, "vulnerabilities.enabled": true };

async function settings(): Promise<{ settings: api.SettingDescriptor[] }> {
    const all = (await import("./catalog/settings.json")).default as Omit<api.SettingDescriptor, "effective" | "source">[];
    return { settings: all.map((s) => (s.key in CHANGED ? { ...s, db: CHANGED[s.key], effective: CHANGED[s.key], source: "db" } : { ...s, effective: s.default, source: "default" })) };
}

/** Room enough; the disk that fills up in the story is one of a host. */
const storage = (): api.ServerStorage => ({
    disks: [{ path: "/data", holds: ["data", "database", "recordings"], free_bytes: 60 * GB, total_bytes: 80 * GB, warn_below_bytes: 8 * GB, level: "" }],
    parts: [{ name: "recordings", bytes: 2_310 * MB }, { name: "database", bytes: 486 * MB }, { name: "agents", bytes: 212 * MB }, { name: "plugins", bytes: 38 * MB }, { name: "other", bytes: 0.4 * MB }],
});

/** All is well: what fails in the story are hosts. */
const checks = (): api.ServerChecks => {
    const now = new Date().toISOString();
    const ok = (name: string, code: string, values: Record<string, unknown> = {}, as_of = now): api.ServerCheck => ({ name, state: "ok", reason: { code, values }, as_of });
    return {
        problems: 0,
        unknown: 0,
        checks: [
            ok("database", "database_ok", { backend: "SQLite" }),
            ok("files", "files_local_ok", { path: "/data" }),
            ok("backup", "backup_ok", { size_bytes: 61.4 * MB }, iso(world.clock.at(3, "17:42:10"))),
            ok("alerts", "channels_ok", { count: 3 }, iso(Date.now() - 12 * 60_000)),
            ok("security", "security_ok", {}, iso(Date.now() - 4 * 3_600_000)),
            { ...ok("disk", "disk_ok", { free_bytes: 60 * GB, total_bytes: 80 * GB }), about: "/data" },
            ok("certificate", "certificate_ok", { name: "platypus.example.com", ends_at: iso(Date.now() + 78 * 86_400_000) }),
        ],
    };
};

const without = (all: { role: string }[]): api.SecondFactorCount => ({ users: all.length, without: all.length });

export const adminRoutes: Routes = {
    "GET /api/v1/version": () => ({ version: VERSION, commit: "", date: "" }),
    "GET /api/v1/admin/new-version": (): api.NewVersionJSON => ({ version: "", security: false }),
    "GET /api/v1/admin/usage-statistics": (): api.Statistics => ({ available: false, ask: false, sharing: false }),
    "GET /api/v1/admin/backup": (): api.ServerBackupJSON => ({ last_at: iso(world.clock.at(3, "17:42:10")), bytes: 61.4 * MB, overdue: false, warn_days: 7 }),
    "GET /api/v1/admin/backup/file": (): api.BackupFileJSON => ({ supported: true, min_password: 12, keep_hours: 24, job: null }),
    "GET /api/v1/admin/checks": checks,
    "GET /api/v1/admin/storage": storage,
    "GET /api/v1/admin/protections": (): api.Protections => ({
        second_factor: "nobody", min_password_length: 12, unknown_publishers: false, account_messages: false, key_with_data: false, host_approval: true,
    }),
    "GET /api/v1/admin/old-recordings": (): api.OldRecordings => ({ count: 0 }),
    "GET /api/v1/admin/second-factor": (): api.SecondFactorCoverage => ({ everybody: without(users()), administrators: without(users().filter((u) => u.role === "admin")) }),
    "GET /api/v1/account/second-factor": (): api.SecondFactorStatus => ({ enabled: false, recovery_codes_left: 0, required: false }),
    "GET /api/v1/account/passkeys": (): api.OwnPasskeys => ({ passkeys: [], unavailable: "" }),
    [`GET ${P}/direct_policy`]: (): api.DirectPolicy => ({ server_enabled: false, enabled: false }),
    [`GET ${P}/relay_policy`]: (): api.RelayPolicy => ({ server_enabled: false, enabled: false, never_hosts: [], refusing_hosts: [] }),
    "GET /api/v1/users": () => ({ users: users() }),
    "GET /api/v1/account-links": () => ({ links: [] }),
    "GET /api/v1/users/roles": choices,
    [`GET ${P}/roles`]: choices,
    [`GET ${P}/members`]: ({ at }) => ({ members: projectOf(at.project).people.map((p): api.MemberResponse => ({ user_id: p.id, username: p.name, role: p.role })) }),
    "GET /api/v1/admin/permissions": () => ({ permissions: PERMISSIONS }),
    "GET /api/v1/admin/roles": () => ({ roles: ROLES.map(role) }),
    "GET /api/v1/admin/roles/:role": ({ at }) => {
        const found = roleOf(at.role);
        return { ...role(found), permissions: found.permissions, document: roleDocument(found) } satisfies api.RoleDetail;
    },
    "GET /api/v1/admin/settings": settings,
    "GET /api/v1/plugins/publishers": (): { publishers: api.PluginPublisherView[] } => ({
        publishers: [
            { key_id: "5C9C41AD529D87AC", name: "Platypus", pubkey: "RWT2xBw2Z+4g+0/yV1fZ1ZS+g7n4wUqs2k1q8Z5W/QomyMfyDJIhv43V", status: "system" },
            { key_id: INDEX_KEY, name: world.index.author, pubkey: "", status: "marketplace", marketplace_plugins: world.index.plugins.map((p) => p.id) },
        ],
    }),
};
