// Frontend client for the per-agent plugin REST endpoints. Mirrors
// the server-side shapes in internal/api/handler_plugins_*.go.
//
// All endpoints are project-admin-gated. They translate HTTP into a
// PluginMgmtRequest streamed against the live agent link, so the
// agent must be connected at request time — `agent not connected`
// surfaces as a 404.

import { WAIT } from "../../answer";
import { authJSON } from "../../auth";
import { type BulkTask, postJSON } from "../bulk";
import { type Page, pagePath } from "../paging";
import type * as api from "../schema.gen";

/** How the server classifies the key that signs a plugin (#475):
 *  the system key, a key a server admin trusts, a key the configured
 *  marketplace index lists for the plugin, or none of these. */
export type PublisherStatus = api.InstalledPlugin["publisher_status"];

/** One installed plugin on the agent. Mirrors operations.InstalledPlugin. */
export type InstalledPlugin = api.InstalledPlugin;

/**
 * List installed plugins on the given agent. Returns [] when the agent
 * has none; throws when the agent is offline (404 from the server).
 */
export async function listPlugins(
    pid: string,
    agentID: string,
): Promise<InstalledPlugin[]> {
    const r = await authJSON<{ plugins: InstalledPlugin[] }>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins`,
        { waitMs: WAIT.host },
    );
    return r.plugins ?? [];
}

/**
 * Toggle a plugin's enabled flag. Disabled plugins stay loaded
 * (cheap) but every Invoke against them returns "plugin disabled"
 * without entering the wasm runtime.
 */
export async function enablePlugin(
    pid: string,
    agentID: string,
    pluginID: string,
    enabled: boolean,
): Promise<void> {
    await authJSON(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins/${encodeURIComponent(pluginID)}`,
        {
            method: "PATCH",
            waitMs: WAIT.host,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ enabled }),
        },
    );
}

export interface UninstallOptions {
    /** Wipe the plugin's state/ subdir too. Default keeps it for
     *  reinstall. */
    purgeState?: boolean;
}

/**
 * Uninstall a plugin. The agent removes the catalog entry + on-disk
 * install dir. If purgeState is true the plugin's state/ subdir
 * (host_kv_* backing store) is also dropped.
 */
export async function uninstallPlugin(
    pid: string,
    agentID: string,
    pluginID: string,
    opts: UninstallOptions = {},
): Promise<void> {
    await authJSON(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins/${encodeURIComponent(pluginID)}`,
        {
            method: "DELETE",
            waitMs: WAIT.host,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ purge_state: !!opts.purgeState }),
        },
    );
}

/** The settings of a plugin on a host, their JSON Schema and what they lack. A secret is a
 *  reference, never its value. */
export type PluginSettings = api.PluginSettings;

const settingsPath = (pid: string, agentID: string, pluginID: string) =>
    `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins/${encodeURIComponent(pluginID)}/settings`;

export function getPluginSettings(pid: string, agentID: string, pluginID: string): Promise<PluginSettings> {
    return authJSON(settingsPath(pid, agentID, pluginID), { waitMs: WAIT.host });
}

/** Replaces all settings of the plugin; digest is that of the settings shown. */
export function savePluginSettings(pid: string, agentID: string, pluginID: string, body: api.PluginSettingsRequest): Promise<PluginSettings> {
    return authJSON(settingsPath(pid, agentID, pluginID), {
        method: "PUT",
        waitMs: WAIT.host,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
    });
}

/** What the agent advertised it can run (#406). Mirrors
 *  agentSupportJSON in internal/api/plugin_compat.go. */
export type AgentSupport = api.AgentSupportJSON;

/** A plugin version the server holds back from the agent because the
 *  agent cannot run it. The agent keeps the version it has. */
export type PluginInstallBlock = api.PluginInstallBlockJSON;

export type PluginCompat = api.PluginCompatJSON;

/**
 * Plugin compatibility of an agent: what it advertised it can run and
 * the plugin versions held back from it. Served from the database, so
 * it works while the agent is offline.
 */
export async function getPluginCompat(
    pid: string,
    agentID: string,
): Promise<PluginCompat> {
    const r = await authJSON<PluginCompat>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugin_compat`,
    );
    return {
        agent_support: r.agent_support ?? { legacy: true, host_functions: [], features: [] },
        blocks: r.blocks ?? [],
    };
}

/** One progress phase emitted by the agent during install. */
export type InstallProgress = api.InstallProgressJSON;

/** REST response shape from the install endpoints. Mirrors the Go
 *  installResponse struct. */
export type InstallResult = api.InstallResponse;

export interface InstallFromMarketplaceArgs {
    pluginID: string;
    version: string;
    /** The files that were shown: the server installs no others. */
    buildSHA256: string;
    grantedCapabilities: string[];
    /** Approves the scope change of an install over the installed
     *  plugin (#475): the digest of the change reviewed. */
    approve?: ScopeApproval;
}

/** The approval fields of an install or upgrade body. */
function approvalBody(approve?: ScopeApproval) {
    return approve ? { confirm_scope_change: true, scope_digest: approve.digest } : {};
}

/**
 * Installs a plugin from the marketplace and returns the progress; the last phase is
 * INSTALLED when it worked.
 *
 * 503: no marketplace configured. 502: the publisher's key is missing in the index. 404: no
 * such version.
 */
export async function installFromMarketplace(
    pid: string,
    agentID: string,
    args: InstallFromMarketplaceArgs,
): Promise<InstallResult> {
    return authJSON<InstallResult>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins/install_marketplace`,
        {
            method: "POST",
            waitMs: WAIT.long,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                plugin_id: args.pluginID,
                version: args.version,
                build_sha256: args.buildSHA256,
                granted_capabilities: args.grantedCapabilities,
                ...approvalBody(args.approve),
            }),
        },
    );
}

/**
 * Installs a system plugin that the server has, signed by the system publisher. The
 * progress is that of any install.
 *
 * 503: the server has no system plugins, or no publisher.pub with them. 404: no such plugin
 * or version.
 */
export async function installFromSystem(
    pid: string,
    agentID: string,
    args: Omit<InstallFromMarketplaceArgs, "buildSHA256">,
): Promise<InstallResult> {
    return authJSON<InstallResult>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins/install_system`,
        {
            method: "POST",
            waitMs: WAIT.long,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                plugin_id: args.pluginID,
                version: args.version,
                granted_capabilities: args.grantedCapabilities,
                ...approvalBody(args.approve),
            }),
        },
    );
}

/** A requested capability with the manifest's upper bound on it.
 *  Mirrors pluginbundle.CapabilityScope (internal/pluginbundle/inspect.go). */
export type CapabilityScope = api.CapabilityScope;

/** A plugin.yaml as the server read it. Mirrors inspectResponse in
 *  internal/api/handler_plugins_inspect.go. */
export type PluginBundleInfo = api.InspectResponse;

/**
 * Parse and validate a plugin.yaml on the server (the web UI has no
 * YAML parser), and check its signature.key_id against the publisher
 * public key when one is given. Touches no agent. 400 = the manifest
 * or the key is invalid; the body's error says why.
 */
export async function inspectPluginManifest(
    manifest: Uint8Array,
    publisherPubkey: string,
): Promise<PluginBundleInfo> {
    const r = await authJSON<PluginBundleInfo>(`/api/v1/plugins/inspect`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
            manifest_b64: base64Encode(manifest),
            publisher_pubkey: publisherPubkey,
        }),
    });
    return { ...r, capabilities: r.capabilities ?? [] };
}

export interface InstallFromFilesArgs {
    pluginID: string;
    version: string;
    /** Contents of the .pub file `platypus-cli plugin keygen` wrote. */
    publisherPubkey: string;
    manifest: Uint8Array;
    wasm: Uint8Array;
    signature: Uint8Array;
    grantedCapabilities: string[];
    approve?: ScopeApproval;
}

/**
 * Installs a plugin from files: manifest, wasm, signature and the publisher's public key.
 * The agent verifies the signature and pins the key to its id at first use.
 *
 * 409: the agent cannot run this build (needs_agent_upgrade or unsupported_plugin). What
 * the agent refuses, such as a bad signature, comes back as status "failed".
 */
export async function installFromFiles(
    pid: string,
    agentID: string,
    args: InstallFromFilesArgs,
): Promise<InstallResult> {
    return authJSON<InstallResult>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins`,
        {
            method: "POST",
            waitMs: WAIT.long,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                plugin_id: args.pluginID,
                version: args.version,
                publisher_pubkey: args.publisherPubkey,
                manifest_b64: base64Encode(args.manifest),
                wasm_b64: base64Encode(args.wasm),
                signature_b64: base64Encode(args.signature),
                granted_capabilities: args.grantedCapabilities,
                ...approvalBody(args.approve),
            }),
        },
    );
}

/** Where a bulk install's build comes from: the files an operator
 *  built and signed, or a marketplace version. */
export type BulkInstallSource =
    | { kind: "files"; build: InstallFromFilesArgs }
    | { kind: "marketplace"; pluginID: string; version: string; buildSHA256: string; grantedCapabilities: string[] };

/** One agent's outcome of a bulk install or upgrade. Mirrors
 *  operations.BulkInstallReply. */
export type BulkInstallRow = api.BulkInstallReply;

/** How an install or upgrade changes what a plugin already installed
 *  on an agent may do (#475). Mirrors operations.ScopeChange. */
export type ScopeChange = api.ScopeChange;

/**
 * Install one plugin on many agents of a project (#508), as a bulk task.
 * The build is sent once; the server installs it on each agent, four at a
 * time. At most 500 agents, all in the project.
 */
export async function startBulkInstall(
    pid: string,
    agentIDs: string[],
    selector: string,
    source: BulkInstallSource,
): Promise<BulkTask> {
    const build =
        source.kind === "files"
            ? {
                  source: "inline",
                  plugin_id: source.build.pluginID,
                  version: source.build.version,
                  granted_capabilities: source.build.grantedCapabilities,
                  publisher_pubkey: source.build.publisherPubkey,
                  manifest_b64: base64Encode(source.build.manifest),
                  wasm_b64: base64Encode(source.build.wasm),
                  signature_b64: base64Encode(source.build.signature),
              }
            : {
                  source: "marketplace",
                  plugin_id: source.pluginID,
                  version: source.version,
                  build_sha256: source.buildSHA256,
                  granted_capabilities: source.grantedCapabilities,
              };
    return postJSON(`/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/install_plugin`, {
        agent_ids: agentIDs,
        selector: selector || undefined,
        ...build,
        async: true,
    }, WAIT.long);
}

// ---------------------------------------------------------------------------
// Upgrades and rollbacks (#475)
// ---------------------------------------------------------------------------

/** What upgrading a host's plugin to a marketplace version would do.
 *  Mirrors operations.PluginUpgradePreview. */
export type PluginUpgradePreview = api.PluginUpgradePreview;

function agentPluginPath(pid: string, agentID: string, pluginID: string, op: string): string {
    return `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins/${encodeURIComponent(pluginID)}/${op}`;
}

/** Preview the upgrade (or rollback) of a plugin on one agent. */
export async function previewPluginUpgrade(
    pid: string,
    agentID: string,
    pluginID: string,
    version: string,
): Promise<PluginUpgradePreview> {
    return authJSON<PluginUpgradePreview>(agentPluginPath(pid, agentID, pluginID, "upgrade_preview"), {
        method: "POST",
        waitMs: WAIT.host,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ version }),
    });
}

/** An approval of a scope change: the digest of the change reviewed. */
export interface ScopeApproval {
    digest: string;
}

/** The upgrade's progression and the change it applied. */
export type UpgradeResult = api.PluginUpgradeResponse;

/**
 * Upgrade (or roll back) a plugin on one agent to a marketplace
 * version. A widening change is refused with 409
 * scope_change_needs_approval unless approve names its digest.
 */
export async function upgradePlugin(
    pid: string,
    agentID: string,
    pluginID: string,
    version: string,
    /** The files previewed: the server installs no others. */
    buildSHA256: string,
    approve?: ScopeApproval,
): Promise<UpgradeResult> {
    return authJSON<UpgradeResult>(agentPluginPath(pid, agentID, pluginID, "upgrade"), {
        method: "POST",
        waitMs: WAIT.long,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ version, build_sha256: buildSHA256, ...approvalBody(approve) }),
    });
}

/** One plugin, as signed by one key, on a project's hosts. Mirrors
 *  operations.PluginUpdate. */
export type PluginUpdate = api.PluginUpdate;

/** One page of a project's plugins and their available updates. */
export async function listPluginUpdates(pid: string, cursor?: string): Promise<Page<PluginUpdate>> {
    const r = await authJSON<{ plugins: PluginUpdate[]; next_cursor?: string }>(
        pagePath(`/api/v1/projects/${encodeURIComponent(pid)}/plugins/updates`, { cursor }),
    );
    return { items: r.plugins ?? [], next_cursor: r.next_cursor };
}

/** Every page of a project's plugin updates. A project runs few
 *  distinct plugins, so this is a page or two. */
export async function listAllPluginUpdates(pid: string): Promise<PluginUpdate[]> {
    const out: PluginUpdate[] = [];
    let cursor: string | undefined;
    do {
        const page = await listPluginUpdates(pid, cursor);
        out.push(...page.items);
        cursor = page.next_cursor;
    } while (cursor);
    return out;
}

/**
 * Upgrade one plugin to a marketplace version on many agents, as a bulk
 * task. A host whose scope the change widens is not touched and waits for
 * an approval (retryBulkTask).
 */
export function startBulkPluginUpgrade(
    pid: string,
    agentIDs: string[],
    selector: string,
    pluginID: string,
    version: string,
): Promise<BulkTask> {
    return postJSON(`/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/upgrade_plugin`, {
        agent_ids: agentIDs,
        selector,
        plugin_id: pluginID,
        version,
        async: true,
    });
}

// A call of a plugin on one agent goes through the bulk route with one agent; there is no
// other. The payloads are []byte in Go, so base64 here.

type BulkPluginCallResponse = api.BulkPluginCallResponse;

export class PluginRPCError extends Error {
    constructor(message: string) {
        super(message);
        this.name = "PluginRPCError";
    }
}

/**
 * invokePluginRPC calls a method of a plugin on one agent. request and Resp are JSON as the
 * plugin defines them; Resp is not checked. It throws PluginRPCError for whatever goes
 * wrong.
 */
export async function invokePluginRPC<Resp = unknown>(
    pid: string,
    agentID: string,
    pluginID: string,
    method: string,
    request: unknown,
    options?: { timeoutMs?: number; signal?: AbortSignal },
): Promise<Resp> {
    const requestBytes = new TextEncoder().encode(
        JSON.stringify(request ?? {}),
    );
    const requestB64 = base64Encode(requestBytes);
    const r = await authJSON<BulkPluginCallResponse>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/plugin_call`,
        {
            method: "POST",
            waitMs: WAIT.host,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                agent_ids: [agentID],
                plugin_id: pluginID,
                method,
                payload: requestB64,
                timeout_ms: options?.timeoutMs ?? 0,
            }),
            signal: options?.signal,
        },
    );
    const result = r.results?.[0];
    if (!result) {
        throw new PluginRPCError("no_result");
    }
    if (!result.ok || result.error) {
        throw new PluginRPCError(result.error || "rpc_failed");
    }
    if (!result.payload) {
        // Empty payload is valid (a void-return RPC); caller's Resp
        // type usually allows {}.
        return {} as Resp;
    }
    const responseBytes = base64Decode(result.payload);
    const responseText = new TextDecoder().decode(responseBytes);
    if (responseText === "") {
        return {} as Resp;
    }
    return JSON.parse(responseText) as Resp;
}

// base64Encode / base64Decode work on Uint8Array. Wrapped so tests
// can mock them if browser globals are flaky in the test runner.
// Converts in chunks so a multi-megabyte wasm does not build its
// binary string one character at a time.
function base64Encode(bytes: Uint8Array): string {
    const chunk = 0x8000;
    const parts: string[] = [];
    for (let i = 0; i < bytes.length; i += chunk) {
        parts.push(String.fromCharCode(...bytes.subarray(i, i + chunk)));
    }
    return btoa(parts.join(""));
}

function base64Decode(b64: string): Uint8Array {
    const bin = atob(b64);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
}

/** The method that a plugin of any origin may have to show what it found
 *  (docs/design/optional-plugin-pages.md). */
export const REPORT_METHOD = "report";

/** The enabled plugins of a host with a report. It needs rpc:invoke, as the
 *  report does, and not plugins:read. */
export async function listPluginReports(pid: string, agentID: string): Promise<api.ReportingPlugin[]> {
    const { plugins } = await authJSON<api.PluginReports>(`/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugin_reports`);
    return plugins;
}

/** What the plugin found, as it says it: any JSON. */
export async function getPluginReport(pid: string, agentID: string, pluginID: string): Promise<unknown> {
    const { results } = await postJSON<api.BulkPluginCallResponse>(`/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/plugin_call`, {
        agent_ids: [agentID],
        plugin_id: pluginID,
        method: REPORT_METHOD,
        payload: btoa("{}"),
        timeout_ms: 30_000,
    } satisfies api.BulkPluginCallRequest, WAIT.host);
    const [answer] = results;
    if (!answer?.ok) throw new Error(answer?.error);
    return JSON.parse(new TextDecoder().decode(base64Decode(answer.payload ?? "")));
}
