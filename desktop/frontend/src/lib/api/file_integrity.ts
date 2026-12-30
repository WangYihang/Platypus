import { authJSON } from "../auth";
import { type Page, pagePath } from "./paging";
import { readNow } from "./reads";
import type * as api from "./schema.gen";

// The watched files of a host and what changed on them (#466).

/** A file as a scan found it. Untrusted: read from the host. */
export type FileState = api.FileState;

export type FileReview = api.FileVersionView["review"];

/** A state of a file, with the change that led to it. */
export type FileVersion = api.FileVersionView;

export type HostFileIntegrity = api.HostFileIntegrity;

export type FileDiffLine = api.Line;

export type FileDiff = api.FileDiff;

/** The same change on one or more hosts. */
export type FileGroup = api.FileGroup;

export type FileWatchEntry = api.FileWatchEntry;

export type FileWatch = api.FileWatchView;

const ofHost = (pid: string, hid: string) => `/api/v1/projects/${pid}/hosts/${hid}/file-integrity`;
const ofProject = (pid: string) => `/api/v1/projects/${pid}/inventory`;
const send = (method: string, body: unknown) => ({ method, body: JSON.stringify(body) });

export const getFileIntegrity = (pid: string, hid: string) => authJSON<HostFileIntegrity>(ofHost(pid, hid));

export const refreshFileIntegrity = (pid: string, hid: string) =>
    readNow<HostFileIntegrity>(pid, hid, "file-integrity/refresh");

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

/** The look-only hosts of which data of these kinds is stored that they no longer provide. */
export const listStoppedInventory = async (pid: string, kinds: readonly string[]) =>
    (await authJSON<api.StoppedInventory>(`${ofProject(pid)}/stopped?${new URLSearchParams(kinds.map((k) => ["kind", k]))}`)).hosts;

export const getFileWatch = (pid: string) => authJSON<FileWatch>(`${ofProject(pid)}/file-watch`);

export const setFileWatch = (pid: string, watch: Pick<FileWatch, "entries" | "disabled">) =>
    authJSON<FileWatch>(`${ofProject(pid)}/file-watch`, send("PUT", watch));
