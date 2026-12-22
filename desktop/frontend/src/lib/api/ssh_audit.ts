import { authJSON } from "../auth";
import type { InventoryPolicyMode, InventoryRedaction, Severity, SeverityCounts } from "./hosts";
import { type Page, pagePath } from "./paging";

// The SSH audit of a host (#444): how its sshd is set up, its host keys and
// who can log in with a key. Collected by an agent plugin and stored.

export interface SSHAuditFinding {
    check_id: string;
    severity: Severity;
    // high: sshd or the file says so; medium: worked out from the files;
    // low: an assumed default.
    confidence: "high" | "medium" | "low";
    title: string;
    description: string;
    // One place per line.
    evidence: string;
    remediation: string;
}

export interface SSHEffective {
    // sshd: printed by sshd -T. derived: worked out from the files, without
    // the algorithm lists. none: nothing to report.
    source: "sshd" | "derived" | "none";
    settings: { keyword: string; value: string; origin: "sshd" | "config" | "default" }[] | null;
}

export interface SSHConfig {
    // installed is null when it could not be told.
    sshd: { path: string; installed: boolean | null; version: string | null; config_present: boolean };
    // What applies to an ordinary user, and to root.
    effective: SSHEffective;
    effective_root: SSHEffective;
    host_keys: { path: string; type: string; bits: number | null; fingerprint: string }[] | null;
}

interface SSHRedaction {
    redaction: InventoryRedaction;
    masked_values?: number;
}

// The first page has all of this but for the accounts after it.
export interface HostSSHAudit extends SSHRedaction {
    // False before the first collection; the rest is then empty.
    collected: boolean;
    collected_at_unix?: number;
    // Something on the host is not covered.
    incomplete: boolean;
    incomplete_reasons?: string[];
    missing_users?: string[];
    missing_users_total?: number;
    config?: SSHConfig;
    findings?: SSHAuditFinding[];
    errors?: string[];
    users_total: number;
    authorized_keys: number;
    policy_mode: InventoryPolicyMode;
}

export interface SSHKey {
    host_id: string;
    kind: "authorized" | "host";
    user?: string;
    path: string;
    line?: number;
    key_type: string;
    bits?: number;
    fingerprint: string;
    comment?: string;
    options?: { name: string; value?: string; known: boolean }[];
    // Newest login with the key, in microseconds. Absent without
    // inventory:history; empty when no stored login used the key.
    last_login?: { host_us?: number; project_us?: number };
}

const hostPath = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}`;

export function getHostSSHAudit(pid: string, hid: string): Promise<HostSSHAudit> {
    return authJSON<HostSSHAudit>(`${hostPath(pid, hid)}/ssh-audit?limit=1`);
}

export async function listAuthorizedKeys(pid: string, hid: string, cursor?: string): Promise<Page<SSHKey>> {
    const j = await authJSON<{ keys: SSHKey[]; next_cursor?: string }>(
        pagePath(`${hostPath(pid, hid)}/ssh-keys?kind=authorized`, { cursor }),
    );
    return { items: j.keys, next_cursor: j.next_cursor };
}

export interface SSHKeyMatch extends SSHKey {
    hostname: string;
}

export interface SSHKeySearchPage extends Page<SSHKeyMatch>, SSHRedaction {}

/** One of fingerprint (exact) and comment (a part of it) is required. */
export interface SSHKeySearchOpts {
    fingerprint?: string;
    comment?: string;
    kind?: string;
    cursor?: string;
}

export async function searchProjectSSHKeys(pid: string, opts: SSHKeySearchOpts): Promise<SSHKeySearchPage> {
    const params = new URLSearchParams();
    for (const [k, v] of Object.entries(opts)) if (v) params.set(k, v as string);
    const { keys, ...page } = await authJSON<Omit<SSHKeySearchPage, "items"> & { keys: SSHKeyMatch[] }>(
        `/api/v1/projects/${pid}/inventory/ssh-keys/search?${params}`,
    );
    return { items: keys, ...page };
}

export interface SSHAuditRefreshed {
    accounts: number;
    authorized_keys: number;
    host_keys: number;
    findings: SeverityCounts;
    warnings?: string[];
}

export function refreshHostSSHAudit(pid: string, hid: string): Promise<SSHAuditRefreshed> {
    return authJSON<SSHAuditRefreshed>(`${hostPath(pid, hid)}/ssh-audit/refresh`, { method: "POST" });
}
