// How hosts join: the commands and tokens that were issued, and new ones. Nothing answers
// at the address in a new command.

import type * as api from "@/lib/api/schema.gen";

import type { ProjectData } from "../world/contract";
import { DAY, HOUR, OPENED, iso, now } from "../world/time";
import { hostsIn, perProject } from "../world/world";
import { USER } from "./about";
import { joined } from "./hosts";
import { page } from "./pages";
import { P, type Routes, SERVER, notFound } from "./server";
import { STARTED } from "./project";

const ENDPOINT = "platypus.example.com:443";
const ONCE = { max_uses: 1, revoked: false, server_endpoint: ENDPOINT, pat_max_uses: 1, pat_ttl_seconds: HOUR, target_os: "linux" };

const newest = (project: string) => hostsIn(project).sort((a, b) => joined(b) - joined(a)).slice(0, 4);
const WAITS = OPENED - 5 * HOUR - 1571;

function installsOf({ id, awaited }: ProjectData): api.InstallListItem[] {
    const base = { ...ONCE, project_id: id, issued_by_user: USER.id };
    const used = newest(id).map((h, i): api.InstallListItem => {
        const at = joined(h) - 260 - i * 71;
        return {
            ...base, download_id: `install-${h.facts.name}`, status: "consumed", auto_approve: true, uses: 1, pat_description: h.facts.name, issued_by_user: h.role.by?.id ?? USER.id,
            issued_at: iso(at), expires_at: iso(at + DAY), consumed_at: iso(joined(h) - 24), consumed_ip: h.facts.publicIP ?? h.facts.ip, target_arch: h.facts.system.arch,
        };
    });
    if (!awaited) return used;
    return [{ ...base, download_id: `install-${awaited.name}`, status: "active", auto_approve: false, uses: 0, pat_description: awaited.name, issued_at: iso(WAITS), expires_at: iso(WAITS + 7 * DAY), target_arch: awaited.arch }, ...used];
}
const installsIn = perProject(installsOf);

const tokensIn = perProject(({ id }) => newest(id).map((h): api.EnrollmentTokenListItem => ({ token_id: `enroll-${h.facts.name}`, description: h.facts.name, issued_by_user: USER.id, issued_at: iso(joined(h) - 24), expires_at: iso(joined(h) - 24 + HOUR), max_uses: 1, uses: 1, revoked: false, status: "consumed" })));

const keysIn = perProject(({ id }) => newest(id).slice(0, 1).map((h): api.JoinKey => ({
    key_id: "plt_imageofthewebserver2", description: "Image of the web servers", created_by_user: USER.id, created_at: iso(joined(h) - DAY), expires_at: iso(OPENED + 21 * DAY),
    max_uses: 20, uses: 1, status: "pending", server_endpoint: ENDPOINT, includes_server: true, hosts: [], networks: ["10.0.0.0/8"], tags: [{ key: "role", value: "web" }],
})));

function newKey(project: string, asked: api.CreateJoinKeyRequest): api.CreatedJoinKey {
    const keys = keysIn(project);
    const key: api.JoinKey = {
        key_id: `plt_demo${keys.length + 1}`, description: asked.description, created_by_user: USER.id, created_at: iso(now()), expires_at: asked.no_end ? undefined : iso(now() + (asked.ttl_seconds || 30 * DAY)),
        max_uses: asked.no_limit ? undefined : asked.max_uses || 100, uses: 0, status: "pending", server_endpoint: asked.server_endpoint, includes_server: !!asked.include_server,
        hosts: asked.hosts ?? [], networks: asked.networks ?? [], tags: asked.tags ?? [],
    };
    keys.unshift(key);
    return { text: "pjoin_only-in-the-demo", key };
}

/** Those that every project starts with. */
const presets = (project_id = "") => ([["Linux x86_64", "linux", "amd64", "Linux servers / containers"], ["Windows x64", "windows", "amd64", "Windows hosts"], ["macOS Apple Silicon", "darwin", "arm64", "macOS arm64 (M-series)"]] as const).map(
    ([name, os, arch, what], i): api.EnrollmentPresetItem => ({ preset_id: `preset-${i + 1}`, project_id, name, target_os: os, target_arch: arch, description: `Default seed: ${what}.`, is_seed: true, auto_approve: false, ttl_seconds: 300, max_uses: 1, created_at: iso(STARTED), updated_at: iso(STARTED) }),
);

const URL_OF_COMMAND = `${SERVER}/api/v1/install/only-in-the-demo`;
// As in install_downloaders.go: what a tool gets as "$1" is a script, or a token for the agent.
const unix = (bundle: boolean, more: string) => {
    const lost = "platypus: the download did not finish; check the address and its certificate. Nothing was run.";
    const body = (get: string) =>
        bundle
            ? `t=$(${get}); r=$?; { [ "$r" -eq 0 ] && [ -n "$t" ]; } || { echo "${lost}" >&2; exit 1; }; export PLATYPUS_INSTALL_TOKEN="$t"; exec platypus-agent`
            : `s=$(mktemp) || exit 1; if ${get} >"$s" && grep -qF "#platypus-end" "$s"; then sh "$s"; r=$?; else echo "${lost}" >&2; r=1; fi; rm -f "$s"; exit "$r"`;
    const of = (curl: string, wget: string) => ({
        curl: `sh -c '${body(`curl -fsSL --tlsv1.2 --proto-redir =https ${curl}"$1"`)}' sh '${URL_OF_COMMAND}${more}'`,
        wget: `sh -c '${body(`wget --max-redirect=0 -qO- ${wget}"$1"`)}' sh '${URL_OF_COMMAND}${more}'`,
    });
    return { loose: of("-k ", "--no-check-certificate "), strict: of("", "") };
};
const windows = (bundle: boolean, more: string) => {
    const tls = "[Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12;";
    const of = (shell: string, skip: string) => {
        const url = `'${URL_OF_COMMAND}${more}'`;
        return `${shell} -ExecutionPolicy Bypass -Command "${bundle ? `& { ${tls}Set-Variable ErrorActionPreference Stop;try { Set-Item Env:PLATYPUS_INSTALL_TOKEN (Invoke-RestMethod ${skip}-UseBasicParsing -Uri ${url}); & platypus-agent.exe } finally { Remove-Item Env:PLATYPUS_INSTALL_TOKEN -ErrorAction Ignore }; exit (Get-Variable LASTEXITCODE -ValueOnly) }` : `${tls}iwr -useb ${skip}${url} | iex`}"`;
    };
    const both = (skip: string) => ({ powershell: of("powershell", ""), pwsh: of("pwsh", skip) });
    return { loose: both("-SkipCertificateCheck "), strict: both("") };
};

function issue(project_id: string, asked: api.IssueInstallRequest): api.IssueInstallResponse {
    const installs = installsIn(project_id);
    const { target_os: os = "", target_arch: arch = "", max_uses: most = 1, ttl_seconds: ttl = HOUR } = asked;
    const made = { ...ONCE, project_id, download_id: `install-${installs.length + 1}`, server_endpoint: asked.server_endpoint, max_uses: most, uses: 0, target_os: os, target_arch: arch, expires_at: iso(now() + ttl) };
    installs.unshift({ ...made, status: "active", auto_approve: !!asked.auto_approve, pat_description: asked.pat_description, issued_by_user: USER.id, issued_at: iso(now()) });
    const commands = os === "windows" ? windows : unix;
    const script = commands(false, os === "windows" ? "?os=windows" : "");
    const bundle = commands(true, "?format=bundle");
    return {
        ...made, download_token: "only-in-the-demo", bundle_url: `${URL_OF_COMMAND}?format=bundle`, install_command: Object.values(script.strict)[0]!, certificate: "trusted", skip_tls_verify: false, carries_server_ca: false,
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
    [`GET ${P}/enrollment-presets`]: ({ at }) => ({ presets: presets(at.project) }),
    [`GET ${P}/install-artifacts`]: ({ at, query }) => {
        const { items, next_cursor } = listed(installsIn(at.project), query);
        return { install_artifacts: items, next_cursor };
    },
    [`POST ${P}/install-artifacts`]: async (c) => issue(c.at.project!, await c.json<api.IssueInstallRequest>()),
    [`DELETE ${P}/install-artifacts/:install`]: ({ at }) => revoke(installsIn(at.project).find((i) => i.download_id === at.install)),
    [`GET ${P}/join_policy`]: (): api.JoinPolicy => ({ enabled: true, search: false }),
    [`GET ${P}/join-keys`]: ({ at, query }) => {
        const { items, next_cursor } = page(keysIn(at.project).filter(() => !query.has("host") || newest(at.project!)[0]?.id === query.get("host")).filter((k) => k.created_by_user === (query.get("made_by") ?? k.created_by_user)).filter((k) => k.status === "pending" || query.get("include_inactive") === "true"), query);
        return { keys: items, next_cursor };
    },
    [`POST ${P}/join-keys`]: async (c) => newKey(c.at.project!, await c.json<api.CreateJoinKeyRequest>()),
    [`DELETE ${P}/join-keys/:key`]: ({ at }) => {
        const key = keysIn(at.project).find((k) => k.key_id === at.key);
        if (!key) throw notFound("join key");
        key.status = "revoked";
        return undefined;
    },
    [`GET ${P}/pat-tokens`]: ({ at, query }) => {
        const { items, next_cursor } = listed(tokensIn(at.project), query);
        return { tokens: items, next_cursor };
    },
    [`DELETE ${P}/pat-tokens/:token`]: ({ at }) => revoke(tokensIn(at.project).find((t) => t.token_id === at.token)),
};
