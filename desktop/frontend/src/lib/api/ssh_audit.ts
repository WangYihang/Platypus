import { WAIT } from "../answer";
import { authJSON } from "../auth";
import { type Page, type PageOf, pagePath } from "./paging";
import type * as api from "./schema.gen";

// The SSH audit of a host (#444): how its sshd is set up, its host keys and
// who can log in with a key. Collected by an agent plugin and stored.

export type SSHEffective = api.Effective;

export type SSHConfig = api.Config;

// The first page has all of this but for the accounts after it.
export type HostSSHAudit = api.HostSSHAudit;

export type SSHKey = api.SSHKeyView;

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

export type SSHKeyMatch = SSHKey;

export type SSHKeySearchPage = PageOf<api.SSHKeySearchResult, "keys">;

/** fingerprint is exact, comment a part of it; without either, every key. */
export interface SSHKeySearchOpts {
    fingerprint?: string;
    comment?: string;
    kind?: string;
    cursor?: string;
}

export async function searchProjectSSHKeys(pid: string, opts: SSHKeySearchOpts): Promise<SSHKeySearchPage> {
    const params = new URLSearchParams();
    for (const [k, v] of Object.entries(opts)) if (v) params.set(k, v as string);
    const { keys, ...page } = await authJSON<api.SSHKeySearchResult>(
        `/api/v1/projects/${pid}/inventory/ssh-keys/search?${params}`,
    );
    return { items: keys, ...page };
}

export type SSHAuditRefreshed = api.SSHAuditRefreshed;

export function refreshHostSSHAudit(pid: string, hid: string): Promise<SSHAuditRefreshed> {
    return authJSON<SSHAuditRefreshed>(`${hostPath(pid, hid)}/ssh-audit/refresh`, { method: "POST", waitMs: WAIT.host });
}
