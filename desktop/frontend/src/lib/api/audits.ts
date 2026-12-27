import { WAIT } from "../answer";
import { authJSON } from "../auth";
import { type Page, pagePath } from "./paging";
import type * as api from "./schema.gen";

// The audits of a host that share their shape: credential files (#478),
// network security (#477) and updates and package trust (#451).
// Collected by an agent plugin and stored.

export type HostAudit = api.HostAudit;

// The redaction is that of an audit whose items have private values.
export type AuditPage<T> = Omit<api.AuditItemsTool, "items"> & Page<T>;

export interface AuditFilter {
    type?: readonly string[];
    user?: string;
    flag?: string;
    flagged?: boolean;
    q?: string;
    limit?: number;
}

export type AuditRefreshed = api.AuditRefreshed;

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
        refresh: (pid: string, hid: string) => authJSON<AuditRefreshed>(`${path(pid, hid)}/refresh`, { method: "POST", waitMs: WAIT.host }),
    };
}

/** A file that tools keep a credential in. Nobody opened it. */
export type CredentialFile = api.CredentialfilesFile;

export const credentialFiles = auditAPI<CredentialFile>("credential-files", "files");

/** What the kernel does with what comes in over a family. */
export type HostFirewall = api.Firewall;

/** A socket that waits for others. */
export type HostListener = api.NetworksecurityListener;

/** The first certificate of a file. The server does not keep it. */
export type HostCertificate = api.Certificate;

/** One thing of a host's network security; the field its type names is set. */
export type NetworkSecurityItem = api.NetworksecurityItem;

export const networkSecurity = auditAPI<NetworkSecurityItem>("network-security", "items");

/** The numbers of pending updates. One that is absent is not known, which is
 *  not zero. */
export type PendingUpdates = api.Updates;

export type PackageUpdate = api.Update;

export type PackageRepository = api.PackageauditRepository;

/** A public key the package manager trusts. */
export type PackageKey = api.Key;

/** The last comparison of installed programs and libraries with their packages. */
export type PackageFileCheck = api.PackageFileCheck;

/** One thing about a host's packages; the field its type names is set. */
export type PackageAuditItem = api.PackageauditItem;

export const packageAudit = {
    ...auditAPI<PackageAuditItem>("package-audit", "items"),
    checkFiles: (pid: string, hid: string) =>
        authJSON<PackageFileCheck>(`/api/v1/projects/${pid}/hosts/${hid}/package-audit/check-files`, { method: "POST", waitMs: WAIT.long }),
};
