import { authJSON } from "../auth";
import type { InventoryPolicyMode, Severity, SeverityCounts } from "./hosts";
import type { InventoryHead, InventoryWarning } from "./inventory_views";
import { type Page, pagePath } from "./paging";

// The watched files of a host and what changed on them (#466).

/** A file as a scan found it. Untrusted: read from the host. */
export interface FileState {
    type: string;
    target?: string;
    // Only for who may read files, and never of a private file.
    sha256?: string;
    size?: number;
    mode?: number;
    uid?: number;
    gid?: number;
    // What the host says. It can be set to anything.
    mtime_unix?: number;
    // Why the content stays on the host.
    private?: string;
    owner_only?: boolean;
}

export type FileReview = "open" | "accepted" | "package" | "undone" | "superseded" | "unwatched" | "baseline";

/** A state of a file, with the change that led to it. */
export interface FileVersion {
    id: string;
    host_id: string;
    path: string;
    severity: Severity;
    // Empty for the state that the first scan found.
    change: "added" | "removed" | "changed" | "";
    seen_at_unix: number;
    after_at_unix?: number;
    state: FileState;
    // The state accepted before the change; absent when there was no file.
    accepted?: FileState;
    review: FileReview;
    reviewed_at_unix?: number;
    reviewed_by?: string;
    note?: string;
    package?: string;
}

export interface HostFileIntegrity extends InventoryHead {
    files: number;
    open: SeverityCounts;
    not_reviewed: number;
    baseline_at_unix?: number;
    unread: { path: string; reason: string }[];
    warnings: InventoryWarning[];
    policy_mode: InventoryPolicyMode;
}

export interface FileDiffLine {
    op: "+" | "-" | " " | "@";
    old?: number;
    new?: number;
    text: string;
}

export interface FileDiff {
    reason?: string;
    lines: FileDiffLine[];
    cut?: boolean;
}

/** The same change on one or more hosts. */
export interface FileGroup {
    path: string;
    state_hash: string;
    severity: Severity;
    state: FileState;
    hosts_total: number;
    // The first few.
    hosts: { host_id: string; hostname: string }[];
    first_seen_unix: number;
    last_seen_unix: number;
}

export interface FileWatchEntry {
    path: string;
    severity: Severity;
    exclude?: string[];
    owner_only?: boolean;
}

export interface FileWatch {
    entries: FileWatchEntry[];
    // The paths of the defaults that are not watched.
    disabled: string[];
    defaults: FileWatchEntry[];
    max_entries: number;
    updated_at_unix?: number;
}

const ofHost = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/file-integrity`;
const ofProject = (pid: string) => `/api/v1/projects/${pid}/inventory`;
const send = (method: string, body: unknown) => ({ method, body: JSON.stringify(body) });

export const getFileIntegrity = (pid: string, hid: string) => authJSON<HostFileIntegrity>(ofHost(pid, hid));

export const refreshFileIntegrity = (pid: string, hid: string) =>
    authJSON<HostFileIntegrity>(`${ofHost(pid, hid)}/refresh`, { method: "POST" });

export async function listWatchedFiles(pid: string, hid: string, q: string, cursor?: string): Promise<Page<FileVersion>> {
    const params = new URLSearchParams(q ? { q } : {});
    const { files, ...page } = await authJSON<Omit<Page<FileVersion>, "items"> & { files: FileVersion[] }>(
        pagePath(`${ofHost(pid, hid)}/files?${params}`, { cursor }),
    );
    return { items: files, ...page };
}

/** The changes of a host, the last first. With a path also the state that
 *  the first scan found. */
export async function listFileChanges(
    pid: string,
    hid: string,
    { path, review }: { path?: string; review?: FileReview },
    cursor?: string,
): Promise<Page<FileVersion>> {
    const params = new URLSearchParams({ ...(path && { path }), ...(review && { review }) });
    const { changes, next_cursor } = await authJSON<{ changes: FileVersion[]; next_cursor?: string }>(
        pagePath(`${ofHost(pid, hid)}/changes?${params}`, { cursor }),
    );
    return { items: changes, next_cursor };
}

export const diffFileChange = (pid: string, hid: string, id: string, against: "accepted" | "previous") =>
    authJSON<FileDiff>(`${ofHost(pid, hid)}/changes/${id}/diff?against=${against}`);

export const acceptFileChanges = (pid: string, hid: string, ids: readonly string[], note: string) =>
    authJSON<{ accepted: number }>(`${ofHost(pid, hid)}/accept`, send("POST", { ids, note }));

export const listFileGroups = (pid: string, q: string) =>
    authJSON<{ groups: FileGroup[]; total: number }>(`${ofProject(pid)}/file-changes?${new URLSearchParams(q ? { q } : {})}`);

export const acceptFileGroup = (pid: string, { path, state_hash }: FileGroup, note: string) =>
    authJSON<{ accepted: number }>(`${ofProject(pid)}/file-changes/accept`, send("POST", { path, state_hash, note }));

export const getFileWatch = (pid: string) => authJSON<FileWatch>(`${ofProject(pid)}/file-watch`);

export const setFileWatch = (pid: string, watch: Pick<FileWatch, "entries" | "disabled">) =>
    authJSON<FileWatch>(`${ofProject(pid)}/file-watch`, send("PUT", watch));
