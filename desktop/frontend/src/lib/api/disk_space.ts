import { ApiError } from "../apiError";
import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// What uses the space of a host's file systems (#582), as in
// internal/operations/ops_disk_space.go. Names and paths come from the host.

export type DiskSpaceFileSystem = api.DiskSpaceFileSystem;

export type FileSystemSpace = api.FileSystemSpace;

export type HostDiskSpace = api.HostDiskSpace;

/** A file, or a directory with its largest entries. */
export type DiskSpaceTree = api.DiskSpaceTree;

export type DiskSpaceDeleted = api.DiskSpaceDeleted;

export type DiskSpaceKnown = api.DiskSpaceKnown;

export type DiskSpaceResult = api.DiskSpaceResult;

export type DiskSpaceProgress = api.DiskSpaceProgress;

const base = (pid: string, hid: string) => `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}/disk-space`;

/** The file systems of a host, each with when it was last searched. */
export const getHostDiskSpace = (pid: string, hid: string) => authJSON<HostDiskSpace>(base(pid, hid));

/** The last search of a file system. */
export async function getDiskSpaceResult(pid: string, hid: string, mountpoint: string): Promise<DiskSpaceResult> {
    const got = await authJSON<HostDiskSpace>(`${base(pid, hid)}?${new URLSearchParams({ mountpoint }).toString()}`);
    return got.result!;
}

/** Searches a file system now. Aborting the signal cancels the search. */
export async function searchDiskSpace(
    pid: string,
    hid: string,
    mountpoint: string,
    { signal, onProgress }: { signal: AbortSignal; onProgress: (p: DiskSpaceProgress) => void },
): Promise<DiskSpaceResult | undefined> {
    const response = await authFetch(`${base(pid, hid)}/search`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ mountpoint }),
        signal,
    });
    const reader = response.body!.pipeThrough(new TextDecoderStream()).getReader();
    // One line of JSON a second; the last one has the result or the error.
    for (let rest = ""; ; ) {
        const { done, value } = await reader.read();
        if (done) return undefined;
        const lines = (rest + value).split("\n");
        rest = lines.pop()!;
        for (const line of lines) {
            const got = JSON.parse(line) as api.DiskSpaceEvent & { error?: string };
            if (got.result) return got.result;
            if (got.error) throw new ApiError(502, line);
            if (got.progress) onProgress(got.progress);
        }
    }
}
