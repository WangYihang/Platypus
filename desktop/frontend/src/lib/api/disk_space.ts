import { ApiError, type ErrorBody } from "../apiError";
import { authFetch, authJSON } from "../auth";

// What uses the space of a host's file systems (#582), as in
// internal/operations/ops_disk_space.go. Names and paths come from the host.

export interface DiskSpaceFileSystem {
    mountpoint: string;
    device: string;
    type: string;
    total_bytes: number;
    used_bytes: number;
    /** 0 when there is no fixed number. */
    inodes: number;
    inodes_used: number;
}

export interface DiskSpaceSearched {
    searched_at_unix: number;
    duration_ms: number;
    /** The limit that ended the search early: sizes are at least what is shown. */
    stopped_after?: "time" | "directories" | "hard_links";
}

export interface FileSystemSpace extends DiskSpaceFileSystem {
    last_search?: DiskSpaceSearched;
}

export interface HostDiskSpace {
    file_systems?: FileSystemSpace[];
    /** Why the host cannot be searched now. */
    unavailable?: ErrorBody;
    result?: DiskSpaceResult;
}

/** A file, or a directory with its largest entries. */
export interface DiskSpaceTree {
    name: string;
    bytes: number;
    directory?: boolean;
    entries?: DiskSpaceTree[];
    others?: number;
    others_bytes?: number;
    /** Its entries were not kept, as it is small. */
    cut?: boolean;
}

export interface DiskSpaceDeleted {
    path: string;
    bytes: number;
    pid: number;
    process: string;
    service?: string;
    container?: boolean;
    processes: number;
}

export interface DiskSpaceKnown {
    kind: string;
    path: string;
    bytes: number;
}

export interface DiskSpaceResult extends DiskSpaceSearched {
    file_system: DiskSpaceFileSystem;
    files: number;
    directories: number;
    unreadable_directories: number;
    agent_is_root: boolean;
    shared_blocks: boolean;
    found_bytes: number;
    unexplained_bytes: number;
    largest_files: { path: string; bytes: number }[];
    deleted: DiskSpaceDeleted[];
    deleted_files: number;
    deleted_bytes: number;
    known: DiskSpaceKnown[];
    most_entries: { path: string; entries: number }[];
    tree: DiskSpaceTree;
}

export interface DiskSpaceProgress {
    files: number;
    directories: number;
    bytes: number;
    elapsed_ms: number;
}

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
): Promise<DiskSpaceResult> {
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
        if (done) throw new Error("The connection broke off before the search was done");
        const lines = (rest + value).split("\n");
        rest = lines.pop()!;
        for (const line of lines) {
            const got = JSON.parse(line) as { progress?: DiskSpaceProgress; result?: DiskSpaceResult; error?: string };
            if (got.result) return got.result;
            if (got.error) throw new ApiError(502, line);
            if (got.progress) onProgress(got.progress);
        }
    }
}
