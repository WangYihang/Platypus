// How hosts join: the commands and tokens that were issued, and new ones. Nothing answers
// at the address in a new command.

import type * as api from "@/lib/api/schema.gen";

import { ADA, BEN } from "../world/people";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import { PROJECT, fleet } from "../world/world";
import { USER } from "./about";
import { joined } from "./hosts";
import { page } from "./pages";
import { P, type Routes, SERVER, notFound } from "./server";
import { STARTED } from "./project";

const ENDPOINT = "platypus.example.com:443";
const ONCE = { max_uses: 1, revoked: false, server_endpoint: ENDPOINT, project_id: PROJECT, pat_max_uses: 1, pat_ttl_seconds: HOUR, target_os: "linux" };

const newest = [...fleet].sort((a, b) => joined(b) - joined(a)).slice(0, 4);
const WAITS = OPENED - 5 * HOUR - 1571;

const installs: api.InstallListItem[] = [
    { ...ONCE, download_id: "install-edge-02", status: "active", auto_approve: false, uses: 0, pat_description: "edge-02", issued_by_user: ADA.id, issued_at: iso(WAITS), expires_at: iso(WAITS + 7 * DAY), target_arch: "arm64" },
    ...newest.map((h, i): api.InstallListItem => {
        const at = joined(h) - 260 - i * 71;
        return {
            ...ONCE, download_id: `install-${h.facts.name}`, status: "consumed", auto_approve: true, uses: 1, pat_description: h.facts.name, issued_by_user: h.facts.role === "pickup" ? BEN.id : ADA.id,
            issued_at: iso(at), expires_at: iso(at + DAY), consumed_at: iso(joined(h) - 24), consumed_ip: h.facts.publicIP ?? h.facts.ip, target_arch: h.facts.system.arch,
        };
    }),
];

const tokens = newest.map((h): api.EnrollmentTokenListItem => ({ token_id: `enroll-${h.facts.name}`, description: h.facts.name, issued_by_user: ADA.id, issued_at: iso(joined(h) - 24), expires_at: iso(joined(h) - 24 + HOUR), max_uses: 1, uses: 1, revoked: false, status: "consumed" }));

/** Those that every project starts with. */
const presets = ([["Linux x86_64", "linux", "amd64", "Linux servers / containers"], ["Windows x64", "windows", "amd64", "Windows hosts"], ["macOS Apple Silicon", "darwin", "arm64", "macOS arm64 (M-series)"]] as const).map(
    ([name, os, arch, what], i): api.EnrollmentPresetItem => ({ preset_id: `preset-${i + 1}`, project_id: PROJECT, name, target_os: os, target_arch: arch, description: `Default seed: ${what}.`, is_seed: true, auto_approve: false, skip_tls_verification: false, ttl_seconds: 300, max_uses: 1, created_at: iso(STARTED), updated_at: iso(STARTED) }),
);

const URL_OF_COMMAND = `${SERVER}/api/v1/install/only-in-the-demo`;
const commands = (end: (get: string) => string, more: string) => {
    const of = (curl: string, wget: string) => ({ curl: end(`curl -fsSL --tlsv1.2 ${curl}'${URL_OF_COMMAND}${more}'`), wget: end(`wget -qO- ${wget}'${URL_OF_COMMAND}${more}'`) });
    return { loose: of("-k ", "--no-check-certificate "), strict: of("", "") };
};

function issue(asked: api.IssueInstallRequest): api.IssueInstallResponse {
    const { target_os: os = "", target_arch: arch = "", max_uses: most = 1, ttl_seconds: ttl = HOUR } = asked;
    const made = { ...ONCE, download_id: `install-${installs.length + 1}`, server_endpoint: asked.server_endpoint, max_uses: most, uses: 0, target_os: os, target_arch: arch, expires_at: iso(now() + ttl) };
    installs.unshift({ ...made, status: "active", auto_approve: !!asked.auto_approve, pat_description: asked.pat_description, issued_by_user: USER.id, issued_at: iso(now()) });
    const script = commands((get) => `${get} | sh`, "");
    const bundle = commands((get) => `platypus-agent "$(${get})"`, "?format=bundle");
    return {
        ...made, download_token: "only-in-the-demo", bundle_url: `${URL_OF_COMMAND}?format=bundle`, install_command: script.loose.curl,
        install_commands: script.loose, install_commands_strict: script.strict, bundle_commands: bundle.loose, bundle_commands_strict: bundle.strict,
    };
}

const listed = <T extends { status: string }>(all: T[], query: URLSearchParams) => page(all.filter((i) => i.status === "active" || query.get("include_inactive") === "true"), query);

function revoke(found: { revoked: boolean; status: string } | undefined) {
    if (!found) throw notFound("token");
    Object.assign(found, { revoked: true, status: "revoked" });
    return undefined;
}

export const enrollmentRoutes: Routes = {
    [`GET ${P}/enrollment-presets`]: () => ({ presets }),
    [`GET ${P}/install-artifacts`]: ({ query }) => {
        const { items, next_cursor } = listed(installs, query);
        return { install_artifacts: items, next_cursor };
    },
    [`POST ${P}/install-artifacts`]: async (c) => issue(await c.json<api.IssueInstallRequest>()),
    [`DELETE ${P}/install-artifacts/:install`]: ({ at }) => revoke(installs.find((i) => i.download_id === at.install)),
    [`GET ${P}/pat-tokens`]: ({ query }) => {
        const { items, next_cursor } = listed(tokens, query);
        return { tokens: items, next_cursor };
    },
    [`DELETE ${P}/pat-tokens/:token`]: ({ at }) => revoke(tokens.find((t) => t.token_id === at.token)),
};
