import { statusOf } from "../apiError";
import { authFetch, authJSON, authJSONRevalidated } from "../auth";
import type { InventoryKind, PolicyKind } from "../inventoryKinds";
import { fetchRest, MAX_PAGE_LIMIT, type Page, pagePath } from "./paging";

export interface Host {
    id: string;
    project_id: string;
    machine_id?: string;
    fingerprint: string;
    fingerprint_fallback: boolean;
    hostname?: string;
    primary_alias?: string;
    os?: string;
    first_seen_at: string;
    last_seen_at: string;
    // Whether the host is online, as the server decides it. Only the host
    // itself has it, so ask with hostOnline().
    online?: boolean;
    // Round trip between the server and the agent. Absent while the host
    // is offline or not measured yet; in the list up to two minutes old.
    latency_ms?: number;
    // What the host used in the last minute recorded, in percent. Absent
    // while the host is offline or its usage is not recorded.
    usage?: { at: number; cpu?: number; memory?: number; disk?: number; disk_mount?: string };
    // Two running agents share this host's identity and have kept cutting
    // each other's link in the last minutes. Single host only.
    duplicate_agent?: boolean;

    // Rich agent-reported system info. All fields optional — older
    // agents or minimal hosts may leave most of them unset.
    agent_id?: string;
    arch?: string;
    platform?: string;
    platform_family?: string;
    platform_version?: string;
    kernel_version?: string;
    cpu_model?: string;
    num_cpu?: number;
    mem_total_bytes?: number;
    current_user?: string;
    timezone?: string;
    primary_ip?: string;
    primary_ip_info?: RemoteIpInfo;
    primary_mac?: string;
    boot_time_unix?: number;

    // Egress / public IP (migrations 000024 + 000027). egress_ip is
    // what the server saw as the WS upgrade peer (authoritative "where
    // on the internet did this connect from"). public_ipv4 /
    // public_ipv6 are the agent's own DNS-TXT probes forced over each
    // transport family — a dual-stack host populates both with
    // potentially different country / ISP attribution. public_ip is
    // the legacy single-family field kept around so older read paths
    // still work.
    egress_ip?: string;
    egress_ip_info?: RemoteIpInfo;
    public_ip?: string;
    public_ip_info?: RemoteIpInfo;
    public_ipv4?: string;
    public_ipv4_info?: RemoteIpInfo;
    public_ipv6?: string;
    public_ipv6_info?: RemoteIpInfo;

    // Build identity (migration 000023). build_version is semver,
    // build_commit short git SHA, build_date RFC3339. protocol_version
    // is a separate monotonic uint32 used for wire compatibility.
    build_version?: string;
    build_commit?: string;
    build_date?: string;
    protocol_version?: number;

    // Hardware / chassis classification (migration 000012).
    machine_type?: string;
    chassis_type?: string;
    product_vendor?: string;
    product_name?: string;
    bios_vendor?: string;
    bios_version?: string;
    gpu_summary?: string;

    // Approval gate (migration 000022). Every fresh enrollment lands
    // in `pending` unless the redeemed PAT carried auto_approve.
    approval_status: "pending" | "approved" | "rejected";
    approval_decided_at?: string;
    approval_decided_by?: string;
    // Only present on rows from listArchivedHosts — the fleet list
    // filters archived hosts out server-side.
    archived_at?: string;
    archived_by?: string;
    archived_reason?: string;
    approval_reason?: string;
    // Identity conflict (migration 000062): set on a pending host
    // whose agent reported the machine id or fingerprint
    // (conflict_field) of another host (conflict_host_id) bound to a
    // different agent. The admin approves it as a new host
    // (approveHost) or lets it take that host over (replaceHost).
    conflict_host_id?: string;
    conflict_field?: "machine_id" | "fingerprint";

    // Latest security-scan summary, ridden onto the hosts list
    // response by a single batched query server-side. `null`
    // (absent on the wire) = host has never been scanned; populated
    // counts (even all-zero) = scanned, possibly clean. The fleet
    // HostCard distinguishes the two visually.
    security_severity_counts?: SeverityCounts | null;
    security_scanned_at_unix?: number;

    // Operator-set tags (#487), ordered by key. Only the list endpoint
    // fills them; absent = no tags.
    tags?: HostTag[];
}

// HostTag is one key or key=value label on a host. value is absent
// (or "") for a bare key.
export interface HostTag {
    key: string;
    value?: string;
    created_by?: string;
    created_at_unix?: number;
}

export type Severity = "critical" | "high" | "medium" | "low" | "info";

export interface SeverityCounts {
    critical: number;
    high: number;
    medium: number;
    low: number;
    info: number;
}

export interface HostSysInfoInterface {
    name: string;
    mac?: string;
    addrs?: string[];
    flags?: string;
    mtu?: number;
    is_up?: boolean;
    is_loopback?: boolean;
}

export interface HostSysInfoDisk {
    device?: string;
    mountpoint?: string;
    fstype?: string;
    total_bytes?: number;
    used_bytes?: number;
}

export interface HostSysInfoUser {
    user?: string;
    terminal?: string;
    host?: string;
    started_at?: number;
}

export interface HostSysInfoGPU {
    vendor?: string;
    model?: string;
    driver?: string;
    driver_version?: string;
    vram_total_bytes?: number;
    vram_used_bytes?: number;
    utilization_pct?: number;
    bus_id?: string;
    uuid?: string;
    index?: number;
}

// Live snapshot from the agent's SysInfo RPC. Distinct from `Host`
// (DB-cached) because it includes dynamic metrics like CPU% and load.
export interface HostSysInfo {
    os?: string;
    arch?: string;
    hostname?: string;
    kernel_version?: string;
    cpu_percent?: number;
    mem_total?: number;
    mem_used?: number;
    mem_available?: number;
    mem_free?: number;
    swap_total?: number;
    swap_used?: number;
    disk_total?: number;
    disk_used?: number;
    platform?: string;
    platform_family?: string;
    platform_version?: string;
    virtualization?: string;
    timezone?: string;
    num_cpu?: number;
    num_cpu_physical?: number;
    cpu_model?: string;
    cpu_mhz?: number;
    boot_time_unix?: number;
    uptime_seconds?: number;
    load1?: number;
    load5?: number;
    load15?: number;
    process_count?: number;
    current_user?: string;
    build_version?: string;
    build_commit?: string;
    build_date?: string;
    protocol_version?: number;
    machine_id?: string;
    default_gateway?: string;
    primary_ip?: string;
    primary_mac?: string;
    public_ip?: string;
    public_ipv4?: string;
    public_ipv6?: string;
    interfaces?: HostSysInfoInterface[];
    disks?: HostSysInfoDisk[];
    users?: HostSysInfoUser[];
    sampled_at_unix?: number;
    error?: string;

    machine_type?: string;
    chassis_type?: string;
    product_vendor?: string;
    product_name?: string;
    bios_vendor?: string;
    bios_version?: string;
    container_runtime?: string;
    gpus?: HostSysInfoGPU[];
}

export interface HostProcess {
    pid: number;
    ppid?: number;
    user?: string;
    name?: string;
    cmdline?: string;
    status?: string;
    cpu_percent?: number;
    mem_percent?: number;
    rss_bytes?: number;
    num_threads?: number;
    created_at_unix?: number;
}

export interface HostProcessList {
    processes?: HostProcess[];
    total_count?: number;
    error?: string;
}

export interface RemoteIpInfo {
    ip: string;
    version?: number;
    is_private?: boolean;
    is_loopback?: boolean;
    country?: string;
    country_code?: string;
    province?: string;
    city?: string;
    isp?: string;
}

export interface SessionRow {
    id: string;
    project_id: string;
    ingress_addr: string;
    host_id: string;
    /** Absent from a host's own list. */
    host_name?: string;
    alias?: string;
    user?: string;
    remote_addr?: string;
    remote_info?: RemoteIpInfo;
    version?: string;
    group_dispatch: boolean;
    connected_at: string;
    disconnected_at?: string;
}

interface HostListPage {
    hosts: Host[];
    next_cursor?: string;
    total?: number;
}

/** What a host list can be narrowed to and ordered by, named as the
 *  server's query parameters. Several values of a filter mean any of
 *  them, several tags all of them. */
export interface HostQuery {
    q?: string;
    status?: readonly string[];
    os?: readonly string[];
    machine_type?: readonly string[];
    /** "outdated": what agent_upgrades/summary lists. */
    agent?: readonly string[];
    tag?: readonly string[];
    /** The id of a HostPlace, "no_address" or "unknown". */
    place?: string;
    sort?: string;
    desc?: boolean;
}

function hostsPath(pid: string, query: HostQuery = {}): string {
    const p = new URLSearchParams();
    for (const [name, value] of Object.entries(query)) {
        for (const v of Array.isArray(value) ? value : [value]) if (v) p.append(name, String(v));
    }
    const q = p.toString();
    return `/api/v1/projects/${pid}/hosts${q && `?${q}`}`;
}

/** Rows a page of the host table holds. */
const HOST_TABLE_PAGE = 100;

/** One page of the hosts matching query. An unchanged page costs a 304. */
export async function listHostPage(pid: string, query: HostQuery, cursor?: string): Promise<Page<Host> & { total: number }> {
    const p = await authJSONRevalidated<HostListPage>(pagePath(hostsPath(pid, query), { limit: HOST_TABLE_PAGE, cursor }));
    return { items: p.hosts, next_cursor: p.next_cursor, total: p.total ?? p.hosts.length };
}

/** Every host matching query, over all pages. */
export async function listMatchingHosts(pid: string, query: HostQuery): Promise<Host[]> {
    const path = pagePath(hostsPath(pid, query), { limit: MAX_PAGE_LIMIT });
    return walkHosts(path, await authJSON<HostListPage>(path));
}

function walkHosts(path: string, first: HostListPage): Promise<Host[]> {
    return fetchRest({ items: first.hosts, next_cursor: first.next_cursor }, async (cursor) => {
        const p = await authJSON<HostListPage>(pagePath(path, { cursor }));
        return { items: p.hosts, next_cursor: p.next_cursor };
    });
}

export interface HostCount {
    hosts: number;
    online: number;
}

/** A place with hosts, as the location database names it. */
export interface HostPlace extends HostCount {
    id: string;
    country: string;
    country_code: string;
    province?: string;
    city?: string;
    /** What is known of the place; its coordinates are of that. */
    precision: "city" | "province" | "country";
    lat: number;
    lon: number;
}

export interface HostPlaces {
    /** The places with the most hosts first. */
    places: HostPlace[];
    no_address: HostCount;
    unknown: HostCount;
    /** false: the server has no location database. */
    database: boolean;
}

/** Where the project's hosts are, but those waiting for approval. */
export function listHostPlaces(pid: string): Promise<HostPlaces> {
    return authJSONRevalidated<HostPlaces>(`/api/v1/projects/${pid}/hosts/places`);
}

/** One value a host list can be filtered by. */
export interface HostFacet {
    value: string;
    count: number;
}

/** The values the filters of a project's host list can have. Hosts
 *  waiting for approval count in status only. */
export interface HostFilterValues {
    status: HostFacet[];
    os: HostFacet[];
    machine_type: HostFacet[];
    tag: HostFacet[];
}

export function listHostFilters(pid: string): Promise<HostFilterValues> {
    return authJSONRevalidated(`/api/v1/projects/${pid}/hosts/filters`);
}

/** Adds one tag to every host of hostIDs, or removes it by key: all of
 *  them or, on an error, none. */
export function bulkTagHosts(
    pid: string,
    body: { host_ids: string[]; key: string; value?: string; remove?: boolean },
): Promise<{ hosts: number; changed: number }> {
    return authJSON(`/api/v1/projects/${pid}/hosts/bulk/tags`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
    });
}

/** The most hosts one bulkTagHosts takes. */
export const MAX_BULK_TAG_HOSTS = 500;

// The whole list read by the last listHosts of a path, with the first
// page it was read under.
const hostWalks = new Map<string, { first: HostListPage; hosts: Host[] }>();

// listHosts returns every live host of the project. The server pages
// the list (#518), so this walks it in the largest pages, following
// next_cursor. The first page revalidates by ETag (#435): every page
// of an unchanged list keeps its ETag, so an unchanged list costs one
// 304 and comes back as the same array without being sent again.
export async function listHosts(pid: string): Promise<Host[]> {
    const path = pagePath(hostsPath(pid), { limit: MAX_PAGE_LIMIT });
    const first = await authJSONRevalidated<HostListPage>(path);
    const prev = hostWalks.get(path);
    if (prev && prev.first === first) return prev.hosts;
    const hosts = await walkHosts(path, first);
    hostWalks.set(path, { first, hosts });
    return hosts;
}

// Hosts in the project still awaiting admin approval, oldest first.
export async function listPendingApprovals(pid: string): Promise<Host[]> {
    const j = await authJSON<{ hosts: Host[] }>(`/api/v1/projects/${pid}/hosts/pending`);
    return j.hosts;
}

export interface HostRef {
    id: string;
    hostname: string;
    alias: string;
    last_seen_at: string;
}

/** The project's unarchived hosts, counted by the server. Rejected hosts
 *  count nowhere. */
export interface HostSummary {
    /** online + offline */
    approved: number;
    online: number;
    offline: number;
    /** The offline hosts seen in the last recently_offline_days days. */
    recently_offline: number;
    recently_offline_days: number;
    pending: number;
    /** The first few of them, the longest away first. */
    recently_offline_hosts: HostRef[];
    /** The first few of them, oldest first. */
    pending_hosts: HostRef[];
}

export async function getHostSummary(pid: string): Promise<HostSummary> {
    return authJSON<HostSummary>(`/api/v1/projects/${pid}/hosts/summary`);
}

// Cheap COUNT(*) for the top-bar badge — single integer instead of full host rows.
export async function pendingApprovalCount(pid: string): Promise<number> {
    const j = await authJSON<{ pending: number }>(
        `/api/v1/projects/${pid}/hosts/pending/count`,
    );
    return j.pending;
}

export async function approveHost(pid: string, hid: string, reason: string): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}/hosts/${hid}/approve`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ reason }),
    });
}

// replaceHost decides an identity conflict for the pending host hid:
// its agent takes over replaceHostID (the host it conflicts with),
// which keeps its id, name and history; the pending row goes, and the
// old agent's certificates are revoked.
export async function replaceHost(
    pid: string,
    hid: string,
    replaceHostID: string,
    reason: string,
): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}/hosts/${hid}/replace`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ replace_host_id: replaceHostID, reason }),
    });
}

export async function rejectHost(pid: string, hid: string, reason: string): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}/hosts/${hid}/reject`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ reason }),
    });
}

// One page of archived hosts, most recently archived first. Separate
// endpoint because listHosts is the live fleet and never includes them.
export async function listArchivedHosts(pid: string, cursor?: string): Promise<Page<Host>> {
    const j = await authJSON<{ hosts: Host[]; next_cursor?: string }>(
        pagePath(`/api/v1/projects/${pid}/hosts/archived`, { cursor }),
    );
    return { items: j.hosts, next_cursor: j.next_cursor };
}

// Archive is a soft delete: the row leaves the fleet list and the
// approval queue, but its recordings, security scans and config audits
// are untouched. Reversible with restoreHost. An agent that re-enrols
// un-archives its own host, so this is for machines that are gone.
export async function archiveHost(pid: string, hid: string, reason: string): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}/hosts/${hid}`, {
        method: "DELETE",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ reason }),
    });
}

export async function restoreHost(pid: string, hid: string): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}/hosts/${hid}/restore`, {
        method: "POST",
    });
}

export async function getHost(pid: string, hid: string): Promise<Host> {
    return authJSON<Host>(`/api/v1/projects/${pid}/hosts/${hid}`);
}

// Server proxies the agent's SysInfo RPC. 404 when the agent is offline.
export async function getHostSysInfo(pid: string, hid: string): Promise<HostSysInfo> {
    return authJSON<HostSysInfo>(`/api/v1/projects/${pid}/hosts/${hid}/sysinfo`);
}

// --- Environment inventory + command history ---------------------
//
// Collected automatically by the host's sys-env-linux and
// sys-command-history-linux system plugins after each agent connect;
// stored server-side so the host page works while the agent is offline.

export interface HostEnvProcess {
    pid: number;
    ppid?: number;
    uid?: number;
    gid?: number;
    user?: string;
    name?: string;
    cmdline?: string[];
    /** The command line was not collected in full: a process split across pages broke off (#521). */
    cmdline_truncated?: boolean;
    executable?: string;
    cwd?: string;
    started_at_unix?: number;
    environment?: Record<string, string>;
    environment_error?: string;
    environment_truncated?: boolean;
    omitted_variables?: number;
}

export interface HostEnvFile {
    path: string;
    kind?: string;
    user?: string;
    variables?: Record<string, string>;
    truncated?: boolean;
    omitted_variables?: number;
}

export interface HostEnvSnapshot {
    collected_at_unix: number;
    hostname?: string;
    agent_pid?: number;
    processes?: HostEnvProcess[];
    files?: HostEnvFile[];
    truncated?: boolean;
    process_count?: number;
    file_count?: number;
    variable_count?: number;
    errors?: string[];
}

// How the server redacted an inventory result for the caller (#460):
// "none" values as stored, "policy" secrets masked by the host's
// inventory policy, "all" every value masked because the caller lacks
// the inventory:secrets permission. Older servers omit it.
export type InventoryRedaction = "none" | "policy" | "all";

export interface HostEnvResponse {
    host_id: string;
    project_id: string;
    collected_at_unix?: number;
    updated_at_unix?: number;
    snapshot: HostEnvSnapshot | null;
    redaction?: InventoryRedaction;
    masked_values?: number;
    policy_mode?: InventoryPolicyMode;
}

export interface HostCommandHistoryEntry {
    id: string;
    host_id: string;
    project_id: string;
    username?: string;
    shell?: string;
    source_path: string;
    entry_index: number;
    line_no?: number;
    occurred_at_unix?: number;
    command: string;
    first_seen_at_unix: number;
    last_seen_at_unix: number;
}

export interface HostCommandHistoryPage extends Page<HostCommandHistoryEntry> {
    total: number;
    redaction?: InventoryRedaction;
    masked_values?: number;
}

// --- Inventory policy (#460) ---------------------------------------

export type InventoryPolicyMode = "full" | "masked" | "disabled";

export interface InventoryPolicy {
    project_id: string;
    host_id?: string;
    mode: InventoryPolicyMode;
    redact_patterns: string[];
    /** No policy of its own at this level: the project's or the default applies. */
    inherited: boolean;
    updated_at_unix?: number;
    updated_by?: string;
    default_redact_patterns: string[];
    /** Automatic (connect-time and scheduled) collection per kind (#461). Older servers omit it. */
    collect?: Partial<Record<PolicyKind, boolean>>;
    /** The older spelling of collect.environment / collect.command_history. */
    collect_env?: boolean;
    collect_history?: boolean;
}

export interface InventoryPolicyUpdate {
    mode?: InventoryPolicyMode;
    redact_patterns?: string[];
    /** Drop this level's policy (a host falls back to its project's). */
    inherit?: boolean;
    collect?: Partial<Record<PolicyKind, boolean>>;
    /** Sent too, for servers that predate `collect`. */
    collect_env?: boolean;
    collect_history?: boolean;
}

function inventoryPolicyPath(pid: string, hid?: string): string {
    return hid
        ? `/api/v1/projects/${pid}/hosts/${hid}/inventory/policy`
        : `/api/v1/projects/${pid}/inventory/policy`;
}

export async function getInventoryPolicy(pid: string, hid?: string): Promise<InventoryPolicy> {
    return authJSON<InventoryPolicy>(inventoryPolicyPath(pid, hid));
}

export async function setInventoryPolicy(
    pid: string,
    update: InventoryPolicyUpdate,
    hid?: string,
): Promise<InventoryPolicy> {
    return authJSON<InventoryPolicy>(inventoryPolicyPath(pid, hid), {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(update),
    });
}

// --- Inventory collection status (#461) ---------------------------

export interface InventoryKindStatus {
    kind: InventoryKind;
    /** The policy allows connect-time and scheduled collection. */
    auto_collect: boolean;
    /** How often it is collected on a schedule; 0 when it is not. Absent from older servers. */
    interval_seconds?: number;
    last_attempt_unix: number;
    last_success_unix: number;
    last_error?: string;
    last_trigger?: "connect" | "manual" | "schedule" | "alert";
    consecutive_failures: number;
    /** What the last successful collection could not read, e.g. a home it was denied (#512). */
    warnings?: string[];
    /** Next scheduled collection while the host is online; 0 when not scheduled. */
    next_run_unix: number;
    /** The system plugin that collects this kind. */
    plugin_id?: string;
    /** The collector is not on the host: another OS, or an older plugin bundle. */
    collector_missing?: boolean;
    /** Set when the server holds the collector back from this agent (#463). */
    held_back?: PluginHold;
}

/** A plugin build the server does not install on an agent too old to run it. */
export interface PluginHold {
    version: string;
    /** e.g. "needs agent upgrade: missing host_fs_listdir_page". */
    reason: string;
    missing: string[];
    /** Upgrading the agent resolves it. */
    needs_agent_upgrade: boolean;
}

export interface InventoryStatus {
    host_id: string;
    online: boolean;
    /** Of the environment and command history; 0 when scheduled collection is off. */
    schedule_interval_seconds: number;
    policy_mode: InventoryPolicyMode;
    kinds: InventoryKindStatus[];
}

export async function getInventoryStatus(pid: string, hid: string): Promise<InventoryStatus> {
    return authJSON<InventoryStatus>(`/api/v1/projects/${pid}/hosts/${hid}/inventory/status`);
}

export async function getHostEnvironment(
    pid: string,
    hid: string,
): Promise<HostEnvResponse> {
    return authJSON<HostEnvResponse>(
        `/api/v1/projects/${pid}/hosts/${hid}/env`,
    );
}

export async function refreshHostEnvironment(
    pid: string,
    hid: string,
): Promise<HostEnvResponse> {
    return authJSON<HostEnvResponse>(
        `/api/v1/projects/${pid}/hosts/${hid}/env/refresh`,
        { method: "POST" },
    );
}

export interface HostControlProof {
    host_id: string;
    project_id: string;
    token: string;
    path: string;
    issued_at: string;
    written_at: string;
    last_error: string;
    updated_at_unix: number;
}

export async function getHostControlProof(
    pid: string,
    hid: string,
): Promise<HostControlProof> {
    return authJSON<HostControlProof>(
        `/api/v1/projects/${pid}/hosts/${hid}/control-proof`,
    );
}

export async function rotateHostControlProof(
    pid: string,
    hid: string,
): Promise<HostControlProof> {
    return authJSON<HostControlProof>(
        `/api/v1/projects/${pid}/hosts/${hid}/control-proof/rotate`,
        { method: "POST" },
    );
}

export interface ListHostCommandHistoryOpts {
    user?: string;
    shell?: string;
    q?: string;
}

const HISTORY_PAGE = 200;

/** One page, newest first. The server counts by offset, which the cursor
 *  of the page holds. */
export async function listHostCommandHistory(
    pid: string,
    hid: string,
    { user, shell, q }: ListHostCommandHistoryOpts = {},
    cursor?: string,
): Promise<HostCommandHistoryPage> {
    const offset = Number(cursor ?? 0);
    const params = new URLSearchParams({ limit: String(HISTORY_PAGE), offset: String(offset) });
    if (user) params.set("user", user);
    if (shell) params.set("shell", shell);
    if (q) params.set("q", q);
    const { entries, ...page } = await authJSON<
        Omit<HostCommandHistoryPage, "items"> & { entries: HostCommandHistoryEntry[] }
    >(`/api/v1/projects/${pid}/hosts/${hid}/command-history?${params}`);
    const next = offset + entries.length;
    return {
        ...page,
        items: entries,
        next_cursor: entries.length > 0 && next < page.total ? String(next) : undefined,
    };
}

export async function refreshHostCommandHistory(
    pid: string,
    hid: string,
): Promise<{ recorded: number; warnings?: string[] }> {
    return authJSON<{ recorded: number; warnings?: string[] }>(
        `/api/v1/projects/${pid}/hosts/${hid}/command-history/refresh`,
        { method: "POST" },
    );
}

export interface ListHostProcessesOpts {
    top?: number;
    sort?: "cpu" | "mem" | "rss" | "pid";
}

// top=0 means "as many as the server cap allows" (500). 404 when offline.
export async function listHostProcesses(
    pid: string,
    hid: string,
    opts: ListHostProcessesOpts = {},
): Promise<HostProcessList> {
    const params = new URLSearchParams();
    if (opts.top != null) params.set("top", String(opts.top));
    if (opts.sort) params.set("sort", opts.sort);
    const qs = params.toString();
    const url = `/api/v1/projects/${pid}/hosts/${hid}/processes${qs ? `?${qs}` : ""}`;
    return authJSON<HostProcessList>(url);
}

// Ad-hoc enrichment for an IP that didn't ride along on a richer
// payload (e.g. sysinfo's public_ip, mesh link telemetry). The
// server caches lookups in-process, and React Query dedupes by IP
// on the client, so a dashboard rendering N copies of the same IP
// only triggers one round trip.
export async function lookupIpInfo(ip: string): Promise<RemoteIpInfo> {
    const qs = new URLSearchParams({ ip }).toString();
    return authJSON<RemoteIpInfo>(`/api/v1/ipinfo?${qs}`);
}

export async function listHostSessions(pid: string, hid: string): Promise<SessionRow[]> {
    const j = await authJSON<{ sessions: SessionRow[] }>(
        `/api/v1/projects/${pid}/hosts/${hid}/sessions`,
    );
    return j.sessions;
}

export interface SessionListOpts {
    live?: boolean;
    since?: Date;
    /** Matches the session's id, user and addresses and its host's names. */
    q?: string;
    host_id?: string;
    user?: string;
    /** "connected_at"; without it the newest are first. */
    sort?: string;
    desc?: boolean;
    limit?: number;
    cursor?: string;
}

/** One page of the project's sessions, newest first. */
export async function listProjectSessions(
    pid: string,
    opts: SessionListOpts = {},
): Promise<Page<SessionRow>> {
    const params = new URLSearchParams();
    if (opts.live !== undefined) params.set("live", String(opts.live));
    if (opts.since) params.set("since", opts.since.toISOString());
    for (const name of ["q", "host_id", "user", "sort"] as const) {
        const value = opts[name];
        if (value) params.set(name, value);
    }
    if (opts.desc) params.set("desc", "true");
    const qs = params.toString();
    const path = `/api/v1/projects/${pid}/sessions${qs ? "?" + qs : ""}`;
    const j = await authJSON<{ sessions: SessionRow[]; next_cursor?: string }>(pagePath(path, opts));
    return { items: j.sessions, next_cursor: j.next_cursor };
}

/** The project's sessions of the last 24 hours, counted by the server. */
export interface SessionStats {
    since: string;
    /** Sessions opened since `since`. */
    total: number;
    /** Sessions connected now, whenever they were opened. */
    live: number;
    /** One entry per hour, oldest first. */
    hourly: { start: string; count: number }[];
    /** The hosts that opened the most sessions, most first. */
    top_hosts: { host_id: string; hostname: string; alias: string; count: number }[];
    /** The last times one of those sessions was opened or closed, newest first. */
    recent: { session_id: string; host_id: string; hostname: string; alias: string; closed: boolean; at: string }[];
}

export async function getSessionStats(pid: string): Promise<SessionStats> {
    return authJSON<SessionStats>(`/api/v1/projects/${pid}/sessions/stats`);
}

// AgentUpgradeRequest is the body the trigger endpoint accepts. Both
// fields are optional: target_version="" defers to the channel head,
// channel="" defaults to "stable" server-side.
export interface AgentUpgradeRequest {
    target_version?: string;
    channel?: string;
}

// AgentUpgradeResponse is the synchronous response from the trigger
// endpoint. The server holds the HTTP request open while the agent
// runs the install, then returns the terminal phase + any error.
//
// status:
//   "exited"      — agent reached PHASE_EXITING and restarts as
//                   the new binary
//   "failed"      — agent reported PHASE_FAILED (see error_code /
//                   error_message for the kind)
//   "in_progress" — server timed out waiting for terminal frame
//                   (slow link); upgrade may still complete
//   "unknown"     — drainUpgradeProgress saw a non-terminal phase
//                   and gave up (proto-version drift)
export interface AgentUpgradeResponse {
    status: "exited" | "failed" | "in_progress" | "unknown";
    phase: string;
    resolved_version?: string;
    error_code?: string;
    error_message?: string;
    bytes_done?: number;
    bytes_total?: number;
}

// triggerAgentUpgrade kicks off a server-driven upgrade against a
// specific agent. Request is admin-only; the server records both an
// "agent.upgrade.start" and an "agent.upgrade.end" activity row, so
// closing the browser tab mid-flight still leaves a forensic trail.
export async function triggerAgentUpgrade(
    pid: string,
    agentID: string,
    body: AgentUpgradeRequest,
): Promise<AgentUpgradeResponse> {
    return authJSON<AgentUpgradeResponse>(
        `/api/v1/projects/${pid}/agents/${agentID}/upgrade`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(body),
        },
    );
}

// --- Security scan -------------------------------------------------

export interface SecurityFinding {
    id: string;
    finding_id: string;
    check_id: string;
    category: string;
    severity: Severity;
    title: string;
    description: string;
    evidence: string;
    remediation: string;
    references?: string[];
    // Present only on the project-level findings endpoint.
    host_id?: string;
    host_name?: string;
    scanned_at_unix?: number;
}

export interface SecurityCheckResult {
    id: string;
    category: string;
    status: "ok" | "skipped" | "error";
    error?: string;
    elapsed_ms: number;
    finding_count: number;
}

export interface HostSecurityScan {
    id: string;
    host_id: string;
    project_id: string;
    started_at_unix: number;
    elapsed_ms: number;
    error?: string;
    severity_counts: SeverityCounts;
    findings: SecurityFinding[];
    checks: SecurityCheckResult[];
}

export interface SecurityScanSummary {
    id: string;
    started_at_unix: number;
    elapsed_ms: number;
    severity_counts: SeverityCounts;
    error?: string;
}

export interface RescanHostOpts {
    check_ids?: string[];
    categories?: string[];
    per_check_timeout_ms?: number;
}

// AvailableCheck describes one registered checker on the agent. The
// UI renders a checklist of these before any scan runs, so users see
// the full set of what *would* be evaluated. `applicable` reflects
// the agent's Applicable() decision at enumeration time — non-
// applicable checks render dimmed (e.g. ssh.config when sshd_config
// is missing).
//
// title / description / references come from the Checker's
// Metadata() and power the Coverage panel — operators see what we
// inspect, what we don't, and how each check maps to standards
// (CIS sections, CVE ids).
export interface AvailableCheck {
    id: string;
    category: string;
    applicable: boolean;
    title?: string;
    description?: string;
    references?: string[];
}

// listAvailableChecks proxies the agent's ListSecurityChecks RPC.
// Returns null when the agent is offline (404) so the UI can fall
// back to deriving the list from the persisted scan's checks[].
export async function listAvailableChecks(
    pid: string,
    hid: string,
): Promise<AvailableCheck[] | null> {
    try {
        const j = await authJSON<{ checks: AvailableCheck[] }>(
            `/api/v1/projects/${pid}/hosts/${hid}/security-checks`,
        );
        return j.checks ?? [];
    } catch (err) {
        if (statusOf(err) === 404) return null;
        throw err;
    }
}

export interface ListProjectFindingsOpts {
    severity?: Severity[];
    category?: string[];
    host_id?: string;
    q?: string;
    // Found as well as what has q in its text, see findingsTitled.
    finding_id?: string[];
    // cursor is next_cursor from the previous page; omit for page 1.
    cursor?: string;
    limit?: number;
}

// One keyset page. total is sent with the first page only and stops
// counting at a cap; total_capped marks it as a lower bound.
export interface ProjectFindingsPage extends Page<SecurityFinding> {
    total?: number;
    total_capped?: boolean;
}

// getHostSecurityScan returns the latest persisted scan, or null when
// the host has never been scanned. Distinguishing "never scanned"
// from "scanned, all clean" is part of the UI's job — keep the null
// pathway intact rather than throwing on 404.
//
// scanID, when supplied, picks one historical scan from the
// per-host history dropdown. ErrNotFound on a stranger's scan id is
// the server's responsibility (handler_hosts_v1 enforces it); we
// surface it as null here for the same reason.
export async function getHostSecurityScan(
    pid: string,
    hid: string,
    scanID?: string,
): Promise<HostSecurityScan | null> {
    const qs = scanID ? `?scan_id=${encodeURIComponent(scanID)}` : "";
    try {
        return await authJSON<HostSecurityScan>(
            `/api/v1/projects/${pid}/hosts/${hid}/security-scan${qs}`,
        );
    } catch (err) {
        if (statusOf(err) === 404) return null;
        throw err;
    }
}

// rescanHost POSTs to the same path. Triggers an agent RPC, persists
// the result server-side, and returns it. Throws on 4xx/5xx —
// callers should surface humanizeError(err) inline rather than
// clobbering the cached read.
export async function rescanHost(
    pid: string,
    hid: string,
    opts: RescanHostOpts = {},
): Promise<HostSecurityScan> {
    return authJSON<HostSecurityScan>(
        `/api/v1/projects/${pid}/hosts/${hid}/security-scan`,
        {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(opts),
        },
    );
}

// listHostScans returns the lightweight history rows for the per-host
// History dropdown. limit defaults to 10, capped server-side at 50.
export async function listHostScans(
    pid: string,
    hid: string,
    limit?: number,
): Promise<SecurityScanSummary[]> {
    const qs = limit && limit > 0 ? `?limit=${limit}` : "";
    const j = await authJSON<{ scans: SecurityScanSummary[] }>(
        `/api/v1/projects/${pid}/hosts/${hid}/security-scans${qs}`,
    );
    return j.scans ?? [];
}

/** The project's critical and high findings, counted by the server. */
export interface FindingsSummary {
    critical: number;
    high: number;
    /** Hosts with at least one of them. */
    hosts: number;
    /** Most first. */
    categories: { category: string; count: number }[];
    /** Approved hosts that have been scanned at all. */
    scanned_hosts: number;
}

export async function getFindingsSummary(pid: string): Promise<FindingsSummary> {
    return authJSON<FindingsSummary>(`/api/v1/projects/${pid}/security-findings/summary`);
}

// listProjectFindings powers the cross-host Security top-tab. The
// server restricts results to the latest scan per host so the
// project view always shows current posture, not historical noise.
export async function listProjectFindings(
    pid: string,
    opts: ListProjectFindingsOpts = {},
): Promise<ProjectFindingsPage> {
    const params = new URLSearchParams();
    if (opts.severity?.length) params.set("severity", opts.severity.join(","));
    if (opts.category?.length) params.set("category", opts.category.join(","));
    if (opts.host_id) params.set("host_id", opts.host_id);
    if (opts.q) params.set("q", opts.q);
    if (opts.finding_id?.length) params.set("finding_id", opts.finding_id.join(","));
    if (opts.cursor) params.set("cursor", opts.cursor);
    if (opts.limit && opts.limit > 0) params.set("limit", String(opts.limit));
    const qs = params.toString();
    const url = `/api/v1/projects/${pid}/security-findings${qs ? "?" + qs : ""}`;
    const { findings, ...page } = await authJSON<Omit<ProjectFindingsPage, "items"> & { findings: SecurityFinding[] }>(url);
    return { items: findings, ...page };
}

// --- Usage over time (#553) ---------------------------------------

export interface MetricsValue {
    avg: number;
    max: number;
}

/** One step. What the host did not report is absent. */
export interface HostMetricsPoint {
    /** Unix time the step begins at. */
    at: number;
    cpu?: MetricsValue;
    memory?: MetricsValue;
    swap?: MetricsValue;
    load?: MetricsValue;
    receive?: MetricsValue;
    transmit?: MetricsValue;
    /** Percent used at most, by mount point. */
    disks?: Record<string, number>;
    /** Percent of the time in which something waited. Linux only. */
    cpu_pressure?: MetricsValue;
    memory_pressure?: MetricsValue;
    io_pressure?: MetricsValue;
    /** What used most, when the host was busy. */
    services?: ServiceUsage[];
}

export interface ServiceUsage {
    /** A systemd unit, a container's short id or a program. */
    name: string;
    container?: boolean;
    cpu: number;
    memory: number;
}

/** A process the kernel ended because memory ran out. */
export interface OomKill {
    at: number;
    /** Absent when only the number is known. */
    process?: string;
    pid?: number;
    memory_bytes?: number;
    service?: string;
    container?: boolean;
    /** The service reached its own limit, not the host. */
    service_limit?: boolean;
    count: number;
}

export interface HostMetrics {
    since: number;
    until: number;
    /** Points further apart have a gap between them. */
    step_seconds: number;
    /** The agent can measure usage. */
    supported: boolean;
    /** Recording is on for this host. */
    recording: boolean;
    points: HostMetricsPoint[];
    oom_kills: OomKill[];
}

export async function getHostMetrics(pid: string, hid: string, seconds: number): Promise<HostMetrics> {
    const until = Math.floor(Date.now() / 1000);
    return authJSON<HostMetrics>(`/api/v1/projects/${pid}/hosts/${hid}/metrics?since=${until - seconds}&until=${until}`);
}
