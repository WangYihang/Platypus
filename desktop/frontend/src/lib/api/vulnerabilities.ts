import { WAIT } from "../answer";
import { authJSON } from "../auth";
import { type PageOf, pagePath } from "./paging";
import type { Refine } from "./refine";
import type * as api from "./schema.gen";

// The known vulnerabilities of the installed packages (#603). Marks are those
// of ./problems, with the package as the item and the id as the problem.

/** One CVE in one package, on all hosts that have it. */
export type Vulnerability = api.OperationsVulnerability;

/** How the comparison of a host went. */
export type HostVulnerabilityCheck = api.HostVulnerabilityCheck;
export type VulnerabilityState = HostVulnerabilityCheck["state"];
export type VulnerabilitySource = api.VulnerabilitySource;

export type VulnerableHost = api.VulnerableHost;

export type VulnerabilitiesPage = Refine<
    PageOf<api.Vulnerabilities, "vulnerabilities">,
    { items: Vulnerability[]; states: Partial<Record<VulnerabilityState, number>> }
>;

export interface VulnerabilitiesQuery {
    severity: readonly string[];
    host_id?: string;
    package?: string;
    tag?: string;
    q: string;
    repaired: boolean;
    no_kernel: boolean;
    expected: boolean;
    sort: string;
    desc: boolean;
}

const base = (pid: string) => `/api/v1/projects/${pid}`;

export async function listVulnerabilities(pid: string, query: VulnerabilitiesQuery, cursor?: string): Promise<VulnerabilitiesPage> {
    const params = new URLSearchParams([...query.severity.map((s) => ["severity", s]), ["sort", query.sort], ["desc", String(query.desc)]]);
    for (const id of ["host_id", "package", "tag", "q"] as const) if (query[id]) params.set(id, query[id]);
    for (const id of ["repaired", "no_kernel", "expected"] as const) if (query[id]) params.set(id, "true");
    const { vulnerabilities, ...page } = await authJSON<Omit<VulnerabilitiesPage, "items"> & { vulnerabilities: Vulnerability[] }>(
        pagePath(`${base(pid)}/vulnerabilities?${params}`, { cursor }),
    );
    return { ...page, items: vulnerabilities };
}

/** The hosts that have a vulnerability in a package. */
export async function listVulnerabilityHosts(
    pid: string,
    of: { vulnerability: string; package: string; tag?: string },
    cursor?: string,
): Promise<PageOf<api.VulnerableHosts, "hosts">> {
    const params = new URLSearchParams({ vulnerability: of.vulnerability, package: of.package, ...(of.tag && { tag: of.tag }) });
    const { hosts, next_cursor } = await authJSON<api.VulnerableHosts>(pagePath(`${base(pid)}/vulnerabilities/hosts?${params}`, { cursor, limit: 20 }));
    return { items: hosts, next_cursor };
}

/** Reads the packages of the host now; the server compares them within a minute. */
export const refreshHostVulnerabilities = (pid: string, hid: string) =>
    authJSON<HostVulnerabilityCheck>(`${base(pid)}/hosts/${hid}/vulnerabilities/refresh`, { method: "POST", waitMs: WAIT.host });
