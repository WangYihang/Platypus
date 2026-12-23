// Frontend client for the per-agent plugin REST endpoints. Mirrors
// the server-side shapes in internal/api/handler_plugins_*.go.
//
// All endpoints are project-admin-gated. They translate HTTP into a
// PluginMgmtRequest streamed against the live agent link, so the
// agent must be connected at request time — `agent not connected`
// surfaces as a 404.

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
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ purge_state: !!opts.purgeState }),
        },
    );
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
 * Install a plugin from the marketplace catalog. Server fetches the
 * artefacts (no CORS), verifies sha256, then streams into the agent's
 * install pipeline. Returns the full progress array — last entry's
 * phase is INSTALLED on the happy path.
 *
 * 503 = catalog/marketplace not configured on the server.
 * 502 = catalog row exists but has no publisher pubkey (sync needed).
 * 404 = no row matching plugin_id+version.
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

/**
 * Install a SYSTEM plugin from the server's local catalog under
 * <data-dir>/system-plugins/. Distinct from the marketplace path
 * because system plugins are signed by the system publisher key
 * and live on the server's local disk (the publisher writes them
 * there at compose-up; production seeds them out-of-band). Same
 * agent-side install pipeline — verify_sig, sha256, load — so the
 * progress array shape matches.
 *
 * 503 = WithSystemBundle was not called on the handler (no data-dir).
 * 404 = the plugin / version isn't staged on this server.
 * 503 = system bundle is missing publisher.pub at its root.
 */
export async function installFromSystem(
    pid: string,
    agentID: string,
    args: InstallFromMarketplaceArgs,
): Promise<InstallResult> {
    return authJSON<InstallResult>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/${encodeURIComponent(agentID)}/plugins/install_system`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                plugin_id: args.pluginID,
                version: args.version,
                granted_capabilities: args.grantedCapabilities,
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
 * Install a plugin the operator built and signed (#509): the manifest,
 * wasm and signature go inline, base64-encoded, with the publisher's
 * public key. The agent verifies the signature and pins the key to its
 * key id on first use.
 *
 * 409 = the agent cannot run this build (code needs_agent_upgrade or
 * unsupported_plugin). Agent-side failures (bad signature, a key that
 * conflicts with the pinned one) come back as status "failed".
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
    | { kind: "marketplace"; pluginID: string; version: string; grantedCapabilities: string[] };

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
                  granted_capabilities: source.grantedCapabilities,
              };
    return postJSON(`/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/install_plugin`, {
        agent_ids: agentIDs,
        selector: selector || undefined,
        ...build,
        async: true,
    });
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
    approve?: ScopeApproval,
): Promise<UpgradeResult> {
    return authJSON<UpgradeResult>(agentPluginPath(pid, agentID, pluginID, "upgrade"), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ version, ...approvalBody(approve) }),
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

// ---------------------------------------------------------------------------
// invokePluginRPC — single-agent wrapper around POST .../bulk/plugin_call
// ---------------------------------------------------------------------------
//
// The dedicated single-agent plugin_call endpoint doesn't exist on the
// server; we piggy-back on the bulk endpoint with a one-element
// agent_ids list. That endpoint is well-tested
// (handler_bulk_plugin_call_v2_test.go, 5 specs) and already enforces
// the cross-project pivot guard, the operator role, and the RPC rate
// limiter. Adding a separate single-agent endpoint would be
// redundant plumbing for zero new behaviour.
//
// Wire encoding: the payload field on both directions is Go []byte,
// which JSON-marshals as base64. We do the round-trip inside this
// helper so callers see only the high-level JSON object on both
// sides (the per-plugin RPC's request body / response body).

type BulkPluginCallResponse = api.BulkPluginCallResponse;

export class PluginRPCError extends Error {
    constructor(message: string) {
        super(message);
        this.name = "PluginRPCError";
    }
}

/**
 * invokePluginRPC fires a single plugin RPC against a single agent.
 *
 * `request` is the high-level JSON payload the plugin's wasm method
 * expects (as defined by the plugin's manifest rpc.<name>.request);
 * the helper handles the base64 wire encoding internally.
 *
 * `Resp` is the high-level shape the plugin's wasm returns. Caller
 * supplies the type; the helper just JSON.parses the (base64-decoded)
 * response payload and casts.
 *
 * Throws PluginRPCError on any non-OK outcome (transport error,
 * agent_offline, plugin app error). Returns the parsed plugin
 * response body on success.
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

/** What the plugin found, as it says it: any JSON. */
export async function getPluginReport(pid: string, agentID: string, pluginID: string): Promise<unknown> {
    const { results } = await postJSON<api.BulkPluginCallResponse>(`/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/plugin_call`, {
        agent_ids: [agentID],
        plugin_id: pluginID,
        method: REPORT_METHOD,
        payload: btoa("{}"),
        timeout_ms: 30_000,
    } satisfies api.BulkPluginCallRequest);
    const [answer] = results;
    if (!answer?.ok) throw new Error(answer?.error);
    return JSON.parse(new TextDecoder().decode(base64Decode(answer.payload ?? "")));
}
