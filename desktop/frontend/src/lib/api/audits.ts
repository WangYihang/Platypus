import { authJSON } from "../auth";
import type { InventoryPolicyMode, Severity, SeverityCounts } from "./hosts";
import type { InventoryFinding, InventoryHead, InventoryWarning, ValueRedaction } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// The audits of a host that share their shape: credential files (#478),
// network security (#477) and updates and package trust (#451).
// Collected by an agent plugin and stored.

export interface HostAudit extends InventoryHead {
    items_total: number;
    types: Record<string, number>;
    users: string[];
    findings: InventoryFinding[];
    // Left out on purpose, by what it is.
    counts: Record<string, number>;
    warnings: InventoryWarning[];
    // The agent is too old to say who owns a file.
    owners_missing?: boolean;
    policy_mode: InventoryPolicyMode;
}

// The redaction is that of an audit whose items have private values.
export interface AuditPage<T> extends Page<T>, Partial<ValueRedaction> {
    // Matching rows over all pages.
    total: number;
}

export interface AuditFilter {
    type?: readonly string[];
    user?: string;
    flag?: string;
    flagged?: boolean;
    q?: string;
    limit?: number;
}

export interface AuditRefreshed {
    items: number;
    findings: SeverityCounts;
    warnings?: string[];
}

// auditAPI has the calls of one audit; list is the last part of the path of
// its items.
export function auditAPI<T>(audit: string, list: string) {
    const path = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/${audit}`;
    return {
        get: (pid: string, hid: string) => authJSON<HostAudit>(path(pid, hid)),
        list: (pid: string, hid: string, { type, ...filter }: AuditFilter, cursor?: string) => {
            const params = new URLSearchParams((type ?? []).map((t) => ["type", t]));
            for (const [k, v] of Object.entries(filter)) if (v) params.set(k, String(v));
            return authJSON<AuditPage<T>>(pagePath(`${path(pid, hid)}/${list}?${params}`, { cursor }));
        },
        refresh: (pid: string, hid: string) => authJSON<AuditRefreshed>(`${path(pid, hid)}/refresh`, { method: "POST" }),
    };
}

/** A file that tools keep a credential in. Nobody opened it. */
export interface CredentialFile {
    kind: string;
    // Whose home it is in, empty for the files of the system.
    user: string;
    path: string;
    // The name says it holds a credential; else it only may.
    certain: boolean;
    // Empty when no account has the uid.
    owner: string;
    uid?: number;
    gid?: number;
    mode: number;
    size: number;
    mtime_unix: number;
    // The directory that lets no other user in.
    closed_by?: string;
    // The mode of a directory above is not known.
    dirs_unknown?: boolean;
    flags: ItemFlags;
}

export const credentialFiles = auditAPI<CredentialFile>("credential-files", "files");

type ItemFlags = { flag: string; severity: Severity }[];
type AddressScope = "all" | "public" | "private" | "link_local" | "loopback";

/** What the kernel does with what comes in over a family. */
export interface HostFirewall {
    family: "ipv4" | "ipv6";
    state: "default_deny" | "partial" | "open" | "no_tool" | "unknown";
    backend?: string;
    rules: number;
    reason?: string;
}

/** A socket that waits for others. */
export interface HostListener {
    proto: string;
    address: string;
    port: number;
    scope: AddressScope;
    programs: { name: string; user: string; unit?: string }[];
    // What usually has the port; nobody asked it.
    service?: string;
}

/** The first certificate of a file. The server does not keep it. */
export interface HostCertificate {
    path: string;
    // Why it could not be read; then nothing else is set.
    error?: string;
    subject?: string;
    issuer?: string;
    names: string[];
    names_total: number;
    not_before_unix?: number;
    not_after_unix?: number;
    key?: string;
    signature?: string;
    self_signed: boolean;
    ca: boolean;
    more: number;
}

/** One thing of a host's network security; the field its type names is set. */
export interface NetworkSecurityItem {
    type: "firewall" | "listener" | "resolver" | "resolver_file" | "setting" | "certificate";
    firewall?: HostFirewall;
    listener?: HostListener;
    resolver?: { address: string; scope?: AddressScope; operator?: string; path: string; line: number };
    resolver_file?: { path: string; target?: string; mode: number; uid?: number };
    setting?: { name: string; value: string; path: string; line: number };
    certificate?: HostCertificate;
    flags: ItemFlags;
}

export const networkSecurity = auditAPI<NetworkSecurityItem>("network-security", "items");

/** The numbers of pending updates. One that is absent is not known, which is
 *  not zero. */
export interface PendingUpdates {
    manager?: string;
    total?: number;
    // Why the updates are not known.
    unknown?: string;
    listed: number;
    security: "known" | "partly_known" | "not_known";
    security_total?: number;
    security_reason?: string;
    // Updates whose repository does not say what they fix.
    not_marked?: number;
    // When the host last refreshed its lists; the numbers are as old.
    refreshed_unix?: number;
    repository?: string;
}

export interface PackageUpdate {
    name: string;
    arch?: string;
    installed?: string;
    available: string;
    repository?: string;
    security: "yes" | "no" | "not_marked";
    severity?: string;
    advisory?: string;
}

export interface PackageRepository {
    manager: string;
    name: string;
    urls: string[];
    urls_total: number;
    plain_http: boolean;
    enabled: boolean;
    signed: "yes" | "no" | "not_known";
    // What turns the check off.
    setting?: string;
    keys: string[];
    login: boolean;
    path: string;
    line: number;
}

/** A public key the package manager trusts. */
export interface PackageKey {
    manager: string;
    // Why it could not be read; then there is no fingerprint.
    error?: string;
    fingerprint?: string;
    name?: string;
    created_unix?: number;
    all_repositories: boolean;
    // Absent for the RPM database.
    path?: string;
}

/** The last comparison of installed programs and libraries with their packages. */
export interface PackageFileCheck {
    manager: string;
    checked_at_unix: number;
    changed_total: number;
    // Those the agent may not read, so nobody knows.
    not_read: number;
}

/** One thing about a host's packages; the field its type names is set. */
export interface PackageAuditItem {
    type: "updates" | "automatic_updates" | "restart" | "patch" | "update" | "repository" | "key" | "file" | "file_check" | "changed_file";
    updates?: PendingUpdates;
    automatic_updates?: {
        state: "on" | "lists_only" | "off" | "not_known";
        settings: { name: string; value: string; path?: string }[];
    };
    restart?: { state: "needed" | "not_needed" | "not_known"; reason: string; running?: string; newest?: string };
    patch?: { name: string; severity?: string };
    update?: PackageUpdate;
    repository?: PackageRepository;
    file_check?: PackageFileCheck;
    changed_file?: { path: string };
    key?: PackageKey;
    // One that others than root can change.
    file?: { path: string; is_dir: boolean; mode: number; uid?: number; gid?: number };
    flags: ItemFlags;
}

export const packageAudit = {
    ...auditAPI<PackageAuditItem>("package-audit", "items"),
    checkFiles: (pid: string, hid: string) =>
        authJSON<PackageFileCheck>(`/api/v1/projects/${pid}/hosts/${hid}/package-audit/check-files`, { method: "POST" }),
};
