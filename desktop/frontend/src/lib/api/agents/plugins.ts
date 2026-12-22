// Frontend client for the per-agent plugin REST endpoints. Mirrors
// the server-side shapes in internal/api/handler_plugins_*.go.
//
// All endpoints are project-admin-gated. They translate HTTP into a
// PluginMgmtRequest streamed against the live agent link, so the
// agent must be connected at request time — `agent not connected`
// surfaces as a 404.

import { authJSON } from "../../auth";
import { type Page, pagePath } from "../paging";

/** How the server classifies the key that signs a plugin (#475):
 *  the system key, a key a server admin trusts, a key the configured
 *  marketplace index lists for the plugin, or none of these. */
export type PublisherStatus = "system" | "trusted" | "marketplace" | "unknown";

/** One installed plugin on the agent. Mirrors operations.InstalledPlugin. */
export interface InstalledPlugin {
    id: string;
    name: string;
    version: string;
    author: string;
    enabled: boolean;
    granted_capabilities: string[];
    install_unix: number;
    source_url?: string;
    publisher_key_id: string;
    publisher_status: PublisherStatus;
    /** The installed manifest's requested capabilities with their
     *  declared scope (#475). Absent from agents built before it: an
     *  upgrade's scope change is then unknown. */
    declared_scopes?: CapabilityScope[];
}

interface ListResponse {
    plugins: InstalledPlugin[];
}

interface OkResponse {
    status: string;
    plugin_id: string;
    enabled?: boolean;
}

/**
 * List installed plugins on the given agent. Returns [] when the agent
 * has none; throws when the agent is offline (404 from the server).
 */
export async function listPlugins(
    pid: string,
    agentID: string,
): Promise<InstalledPlugin[]> {
    const r = await authJSON<ListResponse>(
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
    await authJSON<OkResponse>(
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
    await authJSON<OkResponse>(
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
export interface AgentSupport {
    /** The agent advertised nothing (built before #406); the lists
     *  are the assumed legacy defaults. */
    legacy: boolean;
    host_functions: string[];
    features: string[];
}

/** A plugin version the server holds back from the agent because the
 *  agent cannot run it. The agent keeps the version it has. */
export interface PluginInstallBlock {
    plugin_id: string;
    /** The version that was NOT installed. */
    version: string;
    /** e.g. "needs agent upgrade: missing host_fs_listdir_page". */
    reason: string;
    missing: string[];
    source: string;
    created_at_ms: number;
    updated_at_ms: number;
}

export interface PluginCompat {
    agent_support: AgentSupport;
    blocks: PluginInstallBlock[];
}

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
export interface InstallProgress {
    phase: string;
    bytes_done?: number;
    bytes_total?: number;
    error_code?: string;
    error_message?: string;
}

/** REST response shape from the install endpoints. Mirrors the Go
 *  installResponse struct. */
export interface InstallResult {
    status: "installed" | "failed" | "in_progress";
    plugin_id: string;
    version: string;
    progress: InstallProgress[];
}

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
 * 424 = catalog row exists but has no publisher pubkey (sync needed).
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
 * 424 = system bundle is missing publisher.pub at its root.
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
 *  Mirrors plugin.CapabilityScope (internal/agent/plugin/inspect.go). */
export interface CapabilityScope {
    family: string;
    paths?: string[];
    commands?: string[];
    hosts?: string[];
}

/** A plugin.yaml as the server read it. Mirrors inspectResponse in
 *  internal/api/handler_plugins_inspect.go. */
export interface PluginBundleInfo {
    plugin_id: string;
    name: string;
    version: string;
    author: string;
    description: string;
    entry: string;
    sig_file: string;
    /** signature.key_id as written in the manifest. */
    manifest_key_id: string;
    /** Id of the public key sent along, when one was. */
    publisher_key_id?: string;
    capabilities: CapabilityScope[];
    requires_features?: string[];
    /** Set when the manifest's key id does not name the public key. */
    key_id_error?: string;
    /** How an install would classify the public key (#475). */
    publisher_status?: PublisherStatus;
}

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

/** One agent's outcome of a bulk install. Mirrors bulkInstallRow in
 *  internal/api/handler_plugins_bulk_install.go. */
export interface BulkInstallRow {
    agent_id: string;
    /** needs_approval: the agent has the plugin and the build widens
     *  its scope, so nothing was sent (#475). up_to_date: an upgrade
     *  found the version already installed. */
    status: "installed" | "failed" | "in_progress" | "incompatible" | "offline" | "needs_approval" | "up_to_date";
    /** The agent's error code of a failed install,
     *  needs_agent_upgrade / unsupported_plugin,
     *  scope_change_needs_approval or plugin_not_installed. */
    code?: string;
    error?: string;
    missing?: string[];
    progress?: InstallProgress[];
    /** The version the agent ran before (#475). */
    from_version?: string;
    scope_change?: ScopeChange;
}

/** How an install or upgrade changes what a plugin already installed
 *  on an agent may do (#475). Mirrors operations.ScopeChange. */
export interface ScopeChange {
    plugin_id: string;
    from_version: string;
    to_version: string;
    /** false: the agent did not report the installed scopes. */
    known: boolean;
    publisher_changed?: boolean;
    from_key_id?: string;
    to_key_id: string;
    added_families?: string[];
    widened?: Record<string, string[]>;
    narrowed?: Record<string, string[]>;
    revoked?: string[];
    newly_declared?: string[];
    granted_capabilities: string[];
    /** The new manifest's scope of the granted families. */
    scopes?: CapabilityScope[];
    widens: boolean;
    digest: string;
}

export interface BulkInstallResponse {
    plugin_id: string;
    version: string;
    results: BulkInstallRow[];
}

/**
 * Install one plugin on many agents of a project (#508). The build is
 * sent once; the server installs it on each agent, four at a time,
 * and answers when every agent is done. At most 500 agents, all in
 * the project; selector is recorded in the activity log only.
 */
export async function bulkInstallPlugin(
    pid: string,
    agentIDs: string[],
    selector: string,
    source: BulkInstallSource,
    approve?: ScopeApproval,
): Promise<BulkInstallResponse> {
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
    const r = await authJSON<BulkInstallResponse>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/install_plugin`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ agent_ids: agentIDs, selector: selector || undefined, ...build, ...approvalBody(approve) }),
        },
    );
    return { ...r, results: r.results ?? [] };
}

// ---------------------------------------------------------------------------
// Upgrades and rollbacks (#475)
// ---------------------------------------------------------------------------

/** What upgrading a host's plugin to a marketplace version would do.
 *  Mirrors operations.PluginUpgradePreview. */
export interface PluginUpgradePreview {
    plugin_id: string;
    from_version: string;
    to_version: string;
    direction: "upgrade" | "downgrade" | "reinstall";
    publisher: {
        key_id: string;
        status: PublisherStatus;
        /** false: the server would refuse the key; code and reason say why. */
        allowed: boolean;
        code?: string;
        reason?: string;
    };
    compatible: boolean;
    incompatible?: { code: string; reason: string; missing?: string[] };
    scope_change: ScopeChange;
    /** The upgrade must be sent with confirm_scope_change. */
    needs_approval: boolean;
}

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
export interface UpgradeResult extends InstallResult {
    from_version: string;
    scope_change?: ScopeChange;
}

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
export interface PluginUpdate {
    plugin_id: string;
    publisher_key_id: string;
    publisher_status: PublisherStatus;
    /** Versions the hosts run, newest first. */
    installed: { version: string; hosts: number }[];
    /** Newest version the marketplace lists signed by the same key. */
    latest_version?: string;
    hosts_behind: number;
    /** How many of them are online. */
    online_hosts_behind: number;
    /** Agent ids of the hosts behind, at most one bulk call (500). */
    behind_agent_ids?: string[];
}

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
 * Upgrade one plugin to a marketplace version on many agents. With
 * approve, the agents whose scope change has that digest are upgraded
 * too; other widening hosts report needs_approval.
 */
export async function bulkUpgradePlugin(
    pid: string,
    agentIDs: string[],
    selector: string,
    pluginID: string,
    version: string,
    approve?: ScopeApproval,
): Promise<BulkInstallResponse> {
    const r = await authJSON<BulkInstallResponse>(
        `/api/v1/projects/${encodeURIComponent(pid)}/agents/bulk/upgrade_plugin`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                agent_ids: agentIDs,
                selector: selector || undefined,
                plugin_id: pluginID,
                version,
                ...approvalBody(approve),
            }),
        },
    );
    return { ...r, results: r.results ?? [] };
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

interface BulkPluginCallResult {
    agent_id: string;
    ok: boolean;
    payload?: string; // base64
    error?: string;
}

interface BulkPluginCallResponse {
    results: BulkPluginCallResult[];
}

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
