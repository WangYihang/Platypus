// Web-mode backend for the @wails/go/app/App alias. Every name the pages
// import from that alias is re-exported here with a REST/WebSocket
// implementation that talks to platypus-server directly. tsconfig.json
// also points the alias here unconditionally so `tsc` type-checks both
// modes against this signature surface. The server's CORS config is `*`
// (see internal/api/rest.go) so cross-origin fetch + WebSocket work.
//
// Auth comes from lib/auth — the JWT session set up by Login.tsx. The
// in-memory access token there is the source of truth; this shim does
// NOT manage its own token store any more (it used to, back when the
// server only spoke the legacy single-secret /auth/token flow).

import { authFetch, authJSON, getSession } from "../lib/auth";
import type { SendTransfer } from "../terminal/transfer";
import { emitEvent } from "./runtime.web";

// ---------- HTTP helpers ------------------------------------------------

async function apiFetch(path: string, init: RequestInit = {}): Promise<Response> {
    return authFetch(path, init);
}
async function apiJSON<T>(path: string, init?: RequestInit): Promise<T> {
    return authJSON<T>(path, init);
}

function getServerURL(): string {
    const s = getSession();
    if (!s) throw new Error("not connected — log in first");
    return s.serverURL;
}

// ---------- Files -------------------------------------------------------
// Pages still call PickFileToUpload → upload path → UploadFile(path). In a
// browser there are no real paths, so we stash the user-picked File in a
// Map keyed by a synthetic "web-file://N" token and return that token as
// the path. UploadFile reads the bytes back out and chunks them to the
// server. Downloads trigger a browser download via a blob URL.

let uploadCounter = 0;
const pendingUploads = new Map<string, File>();
const pendingDownloadNames = new Map<string, string>();

function pickFile(): Promise<File | null> {
    return new Promise((resolve) => {
        const input = document.createElement("input");
        input.type = "file";
        input.style.display = "none";
        document.body.appendChild(input);
        input.addEventListener("change", () => {
            const f = input.files?.[0] ?? null;
            document.body.removeChild(input);
            resolve(f);
        });
        // Firing Cancel on a native file dialog doesn't fire a change event
        // on older browsers, leaving the promise unresolved. window.focus
        // after the picker closes is a heuristic for detecting cancel.
        input.addEventListener("cancel", () => {
            document.body.removeChild(input);
            resolve(null);
        });
        input.click();
    });
}

export async function PickFileToUpload(_title?: string): Promise<string> {
    const f = await pickFile();
    if (!f) return "";
    const id = `web-file://${++uploadCounter}`;
    pendingUploads.set(id, f);
    return id;
}

export async function PickSaveLocation(_title: string, defaultName: string): Promise<string> {
    // Browsers don't expose save-as dialogs. Just stash the requested name —
    // DownloadFile uses it as the filename hint for the <a download> trigger.
    const id = `web-dl://${++uploadCounter}`;
    pendingDownloadNames.set(id, defaultName || "download.bin");
    return id;
}

// PickDirectoryToSave is the desktop directory picker; in web mode we
// have no native equivalent that's available across browsers (the File
// System Access API is gated behind a user gesture and unsupported in
// Firefox/Safari). The shim returns a sentinel "browser-dl-dir://"
// path; Download* helpers downstream see the prefix and fall back to
// per-file <a download> triggers, letting the browser write each file
// into the user's default Downloads folder.
export async function PickDirectoryToSave(_title?: string): Promise<string> {
    return "browser-dl-dir://default";
}

// All file operations target the v2 agent RPC surface. `sessionHash` is
// carried as the legacy parameter name but its value is actually the v2
// agent_id (which is also the session id — see internal/core.AgentLinkService).
//
// v2 REST contract (internal/api/handler_file_v2.go + handler_rpc_v2.go),
// project-scoped under /api/v1/projects/:pid/agents/:agent_id/...:
//   GET    .../fs/read?path=&offset=&length=   → octet-stream
//   PUT    .../fs/write?path=&append=&mkdirs=  → { bytes_written }
//   GET    .../fs/list?path=&cursor=&limit=    → { entries, next_cursor, complete, paged }
//   GET    .../fs/list?path=&browse=1&snapshot=&offset=&limit=&sort=&desc=&dirs_first=&hide_hidden=&q=&fs_order=
//                                              → { entries, browse, snapshot, total, dir_total, offset,
//                                                  has_more, taken_at, too_large, … } (#414)
//   GET    .../fs/stat?path=                   → { entry }
//   DELETE .../fs/remove?path=&recursive=      → 200 or 502
//   POST   .../fs/rename?from=&to=             → 200 or 502
//   POST   .../fs/mkdir?path=&mkdirs=&mode=    → 200 or 502
//   PATCH  .../fs/mode?path=&mode=             → 200 or 502
// Errors surface as HTTP 4xx/5xx bodies; authFetch throws those automatically.
//
// projectID gates RBAC server-side: a viewer of pid A can't read files on
// an agent in pid B even if they know its agent_id (handler_file_v2.go +
// rbac.RequireAgentInProject). Callers always thread Project.id from
// useShell() into these helpers; never hard-code or guess it.

function fsURL(projectID: string, agentID: string, suffix: string): string {
    return `/api/v1/projects/${encodeURIComponent(projectID)}/agents/${encodeURIComponent(agentID)}/fs/${suffix}`;
}

export async function FileSize(projectID: string, sessionHash: string, path: string): Promise<number> {
    const entry = await StatFile(projectID, sessionHash, path);
    return entry.size || 0;
}

const CHUNK_SIZE = 256 * 1024;

export async function ReadFile(
    projectID: string,
    sessionHash: string,
    path: string,
    offset: number,
    size: number,
): Promise<number[]> {
    const q = new URLSearchParams({
        path,
        offset: String(offset),
        length: String(size),
    });
    const r = await apiFetch(fsURL(projectID, sessionHash, `read?${q}`));
    const buf = new Uint8Array(await r.arrayBuffer());
    return Array.from(buf);
}

export async function WriteFile(
    projectID: string,
    sessionHash: string,
    path: string,
    data: number[],
    appendMode: boolean,
): Promise<void> {
    const q = new URLSearchParams({ path, append: String(appendMode) });
    await apiFetch(fsURL(projectID, sessionHash, `write?${q}`), {
        method: "PUT",
        headers: { "Content-Type": "application/octet-stream" },
        body: new Uint8Array(data),
    });
}

export async function DownloadFile(
    projectID: string,
    sessionHash: string,
    remotePath: string,
    localPath: string,
): Promise<void> {
    const name = pendingDownloadNames.get(localPath) || "download.bin";
    pendingDownloadNames.delete(localPath);

    // v2 fs/read streams the whole file in a single HTTP response when
    // offset=0 & length=0 — the server sets Content-Length on full
    // downloads so the browser gets a proper progress bar.
    const q = new URLSearchParams({ path: remotePath, offset: "0", length: "0" });
    const r = await apiFetch(fsURL(projectID, sessionHash, `read?${q}`));
    const blob = await r.blob();

    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    // Revoke lazily — some browsers fire the download after the click handler returns.
    setTimeout(() => URL.revokeObjectURL(url), 1_000);
}

// DownloadFolder walks the remote tree and triggers a browser <a
// download> per file. Kept for backwards compatibility with the few
// callers that still want one-file-per-download — the new archive
// path (DownloadArchive) is preferred for any folder selection.
export async function DownloadFolder(
    projectID: string,
    sessionHash: string,
    remotePath: string,
    _localDir: string,
): Promise<void> {
    const root = remotePath.replace(/\/+$/, "") || "/";
    const stack: string[] = [root];
    while (stack.length > 0) {
        const dir = stack.pop() as string;
        // Every page: a folder download must not drop entries past the
        // first 10,000.
        const entries = await ListDirAll(projectID, sessionHash, dir);
        for (const entry of entries) {
            if (entry.error) continue;
            if (entry.isSymlink) continue;
            const child = dir.endsWith("/") ? `${dir}${entry.name}` : `${dir}/${entry.name}`;
            if (entry.isDir) {
                stack.push(child);
                continue;
            }
            // Trigger a browser download with the file's leaf name.
            const id = `web-dl://${++uploadCounter}`;
            pendingDownloadNames.set(id, entry.name);
            await DownloadFile(projectID, sessionHash, child, id);
        }
    }
}

// DownloadArchive packages remote paths into a single archive and
// hands it off as a browser download. The format param matches the
// desktop App.go binding so call sites are mode-agnostic.
//
// As of the agent-side archive rollout this is a thin wrapper around
// lib/archive-download which POSTs once to /fs/archive and streams the
// (real, gzip-compressed) response straight to disk via the File
// System Access API — no per-chunk HTTP roundtrips, no in-memory tar
// build, no fake .tar.gz extension on a plain tar payload. The
// previous chunked path is preserved in git history if anyone needs
// to revert the wire shape.
import {
    downloadArchive as streamingDownloadArchive,
    type ArchiveFormat,
} from "../lib/archive-download";

export async function DownloadArchive(
    projectID: string,
    sessionHash: string,
    remotePaths: string[],
    localPath: string,
    format: string,
): Promise<void> {
    if (remotePaths.length === 0) {
        throw new Error("DownloadArchive: empty selection");
    }
    const requested = (format || "tar.gz").toLowerCase() as ArchiveFormat;
    const filename = pendingDownloadNames.get(localPath) || `archive${extForFormat(requested)}`;
    pendingDownloadNames.delete(localPath);

    await streamingDownloadArchive({
        projectId: projectID,
        agentId: sessionHash,
        paths: remotePaths,
        format: normalizeArchiveFormat(requested),
        filename,
    });
}

function normalizeArchiveFormat(s: string): ArchiveFormat {
    if (s === "tar" || s === "tar.gz" || s === "zip") return s;
    return "tar.gz";
}

function extForFormat(f: ArchiveFormat): string {
    switch (f) {
        case "tar":
            return ".tar";
        case "zip":
            return ".zip";
        default:
            return ".tar.gz";
    }
}

export async function UploadFile(
    projectID: string,
    sessionHash: string,
    remotePath: string,
    localPath: string,
): Promise<void> {
    const f = pendingUploads.get(localPath);
    if (!f) throw new Error(`no pending upload for ${localPath} — did PickFileToUpload run?`);
    pendingUploads.delete(localPath);

    const bytes = new Uint8Array(await f.arrayBuffer());
    // Empty file: truncate the destination with an empty payload.
    if (bytes.length === 0) {
        const q = new URLSearchParams({ path: remotePath, append: "false" });
        await apiFetch(fsURL(projectID, sessionHash, `write?${q}`), {
            method: "PUT",
            headers: { "Content-Type": "application/octet-stream" },
            body: new Uint8Array(0),
        });
        return;
    }
    // First chunk truncates, rest append — matches Go WriteFile semantics.
    for (let off = 0; off < bytes.length; off += CHUNK_SIZE) {
        const slice = bytes.subarray(off, Math.min(off + CHUNK_SIZE, bytes.length));
        const q = new URLSearchParams({
            path: remotePath,
            append: String(off > 0),
        });
        await apiFetch(fsURL(projectID, sessionHash, `write?${q}`), {
            method: "PUT",
            headers: { "Content-Type": "application/octet-stream" },
            body: slice,
        });
    }
}

// ---------- File management (list / stat / delete / rename / mkdir / chmod)
// These mirror the Wails-side App methods with the same signatures. The
// UI imports them from the platform barrel, so switching desktop ↔ web is
// transparent.

export interface FileEntryDTO {
    name: string;
    size: number;
    // Permission bits (0o7777), null when the host did not report them.
    mode: number | null;
    modTimeUnix: number;
    isDir: boolean;
    isSymlink: boolean;
    symlinkTarget?: string;
    error?: string;
    // Server-derived MIME type. Optional because older agents won't
    // include it; viewers fall back to extension sniffing in that case.
    mime?: string;
}

export interface ListDirResult {
    entries: FileEntryDTO[];
    total: number;
    eof: boolean;
}

// v2 wire shape for FileEntry (proto json tags from pkg/proto/v2/rpc.proto).
// Directory / symlink type bits are encoded in the Go FileMode; we derive
// the booleans the UI expects here so existing call sites keep working.
export interface V2FileEntry {
    name: string;
    mode: number;
    // False or absent with no permission bit set: permissions unknown.
    mode_known?: boolean;
    size: number;
    mtime_unix_nano: number;
    symlink_target?: string;
    mime?: string;
}

// Go os.FileMode type bits (see src/os/types.go in the Go source):
//   ModeDir      = 1 << 31
//   ModeSymlink  = 1 << 27
const GO_MODE_DIR = 1 << 31;
const GO_MODE_SYMLINK = 1 << 27;

// POSIX S_IFMT bits — wasm system plugins (sys-files-read, sys-info)
// emit raw POSIX mode bits where the file type sits in 0o170000:
//   S_IFDIR  = 0o040000
//   S_IFLNK  = 0o120000
//
// We accept both encodings because the legacy Go file_list_stream
// emitted Go's os.FileMode (bit 31), while every wasm replacement
// post-Phase-B emits POSIX. Without both checks, a wasm-served
// listdir renders every entry as a regular file (folder icons gone,
// double-click opens the editor instead of navigating).
const POSIX_S_IFMT = 0o170000;
const POSIX_S_IFDIR = 0o040000;
const POSIX_S_IFLNK = 0o120000;

function modeIsDir(mode: number): boolean {
    // Coerce to unsigned 32-bit so `& (1<<31)` works against a signed
    // JS number; otherwise (1<<31) flips the sign and the AND fails
    // for naturally-positive values.
    const unsigned = mode >>> 0;
    if ((unsigned & GO_MODE_DIR) !== 0) return true;
    return (mode & POSIX_S_IFMT) === POSIX_S_IFDIR;
}

function modeIsSymlink(mode: number): boolean {
    const unsigned = mode >>> 0;
    if ((unsigned & GO_MODE_SYMLINK) !== 0) return true;
    return (mode & POSIX_S_IFMT) === POSIX_S_IFLNK;
}

export function adaptEntry(e: V2FileEntry): FileEntryDTO {
    const mode = e.mode ?? 0;
    const permissions = mode & 0o7777;
    return {
        name: e.name,
        size: e.size ?? 0,
        mode: e.mode_known || permissions !== 0 ? permissions : null,
        modTimeUnix: e.mtime_unix_nano ?? 0,
        isDir: modeIsDir(mode),
        isSymlink: modeIsSymlink(mode),
        symlinkTarget: e.symlink_target,
        mime: e.mime,
    };
}

// ListDirPage is one page of a directory listing (#409).
//   - nextCursor: pass back to ListDirPage for the next page; "" on the
//     last page and from agents that cannot page.
//   - complete: the listing provably reached the end of the directory.
//     False with a nextCursor, and when an agent that cannot page
//     returned exactly its 10,000-entry maximum (it may have cut the
//     directory there, with no way to ask for the rest).
//   - paged: the agent honours cursors. False for agents built before
//     paging, or running a sys-files-read that predates it.
export interface ListDirPage {
    entries: FileEntryDTO[];
    nextCursor: string;
    complete: boolean;
    paged: boolean;
}

export async function ListDirPage(
    projectID: string,
    sessionHash: string,
    path: string,
    cursor = "",
    limit = 0,
): Promise<ListDirPage> {
    const q = new URLSearchParams({ path });
    if (cursor) q.set("cursor", cursor);
    if (limit > 0) q.set("limit", String(limit));
    const resp = await apiJSON<{
        entries?: V2FileEntry[];
        next_cursor?: string;
        complete?: boolean;
        paged?: boolean;
    }>(fsURL(projectID, sessionHash, `list?${q}`));
    const entries = (resp.entries || []).map(adaptEntry);
    const nextCursor = resp.next_cursor || "";
    return {
        entries,
        nextCursor,
        // A server built before paging sends neither field; its
        // listing is whatever the agent returned, so treat it like an
        // agent that cannot page: complete unless it hit the cap.
        complete: resp.complete ?? (nextCursor === "" && entries.length !== LIST_DIR_AGENT_PAGE_MAX),
        paged: resp.paged ?? false,
    };
}

// LIST_DIR_AGENT_PAGE_MAX mirrors the agent's per-reply maximum
// (internal/api listDirAgentPageMax).
export const LIST_DIR_AGENT_PAGE_MAX = 10_000;

// Sort keys the agent's browse snapshots accept (#414).
export type BrowseSort = "name" | "size" | "mtime" | "mode" | "type";

// BrowseOptions select one page of a browse snapshot.
//   - snapshot: the id from an earlier page; "" builds a fresh one.
//   - offset/limit: the page.
//   - sort/desc/dirsFirst/hideHidden/q: applied by the agent over the
//     whole directory.
//   - fsOrder: page a directory too large to snapshot in filesystem
//     order (after a page said tooLarge).
export interface BrowseOptions {
    snapshot?: string;
    offset?: number;
    limit?: number;
    sort?: BrowseSort;
    desc?: boolean;
    dirsFirst?: boolean;
    hideHidden?: boolean;
    q?: string;
    fsOrder?: boolean;
}

// BrowsePage is one /fs/list browse reply.
//   - browse: the agent served it from a snapshot, so sort, filter and
//     offset applied to the whole directory. False from agents without
//     snapshots: the page is a plain first page (nextCursor/complete/
//     paged as in ListDirPage) and the fields below are unset.
//   - total/dirTotal: entries matching the filter / in the directory;
//     null when tooLarge.
//   - takenAt: when the snapshot was read, in ms since the epoch.
//   - tooLarge: over the agent's snapshot caps; the page is in
//     filesystem order and only hasMore says whether another follows.
export interface BrowsePage extends ListDirPage {
    browse: boolean;
    snapshot: string;
    total: number | null;
    dirTotal: number | null;
    offset: number;
    hasMore: boolean;
    takenAt: number | null;
    tooLarge: boolean;
}

function browseQuery(path: string, opts: BrowseOptions): URLSearchParams {
    const q = new URLSearchParams({ path, browse: "1" });
    const set = (key: string, value: string | number | boolean | undefined) => {
        if (value === undefined || value === "" || value === false || value === 0) return;
        q.set(key, value === true ? "1" : String(value));
    };
    set("snapshot", opts.snapshot);
    set("offset", opts.offset);
    set("limit", opts.limit);
    set("sort", opts.sort === "name" ? undefined : opts.sort);
    set("desc", opts.desc);
    set("dirs_first", opts.dirsFirst);
    set("hide_hidden", opts.hideHidden);
    set("q", opts.q);
    set("fs_order", opts.fsOrder);
    return q;
}

interface BrowseReply {
    entries?: V2FileEntry[];
    next_cursor?: string;
    complete?: boolean;
    paged?: boolean;
    browse?: boolean;
    snapshot?: string;
    total?: number;
    dir_total?: number;
    offset?: number;
    has_more?: boolean;
    taken_at?: string;
    too_large?: boolean;
}

// browseFields maps the browse part of a reply; absent fields mean an
// agent without snapshots.
function browseFields(resp: BrowseReply): Omit<BrowsePage, keyof ListDirPage> {
    const taken = resp.taken_at ? Date.parse(resp.taken_at) : NaN;
    return {
        browse: resp.browse ?? false,
        snapshot: resp.snapshot || "",
        total: resp.total ?? null,
        dirTotal: resp.dir_total ?? null,
        offset: resp.offset ?? 0,
        hasMore: resp.has_more ?? false,
        takenAt: Number.isNaN(taken) ? null : taken,
        tooLarge: resp.too_large ?? false,
    };
}

export async function ListDirBrowse(
    projectID: string,
    sessionHash: string,
    path: string,
    opts: BrowseOptions = {},
): Promise<BrowsePage> {
    const resp = await apiJSON<BrowseReply>(fsURL(projectID, sessionHash, `list?${browseQuery(path, opts)}`));
    const entries = (resp.entries || []).map(adaptEntry);
    const nextCursor = resp.next_cursor || "";
    return {
        entries,
        nextCursor,
        complete: resp.complete ?? (nextCursor === "" && entries.length !== LIST_DIR_AGENT_PAGE_MAX),
        paged: resp.paged ?? false,
        ...browseFields(resp),
    };
}

// listDirCursorWalk follows name-order cursors from `page` to the end.
async function listDirCursorWalk(
    projectID: string,
    sessionHash: string,
    path: string,
    page: ListDirPage,
    cursor: string,
): Promise<FileEntryDTO[]> {
    const out: FileEntryDTO[] = [];
    for (;;) {
        out.push(...page.entries);
        if (page.nextCursor && page.nextCursor !== cursor) {
            cursor = page.nextCursor;
            page = await ListDirPage(projectID, sessionHash, path, cursor);
            continue;
        }
        if (!page.complete) {
            throw new Error(
                `${path}: listing stopped after ${out.length} entries and this agent cannot list the rest; upgrade the agent`,
            );
        }
        return out;
    }
}

// SNAPSHOT_WALK_ATTEMPTS bounds how often a walk restarts when its
// snapshot is rebuilt under it (expired or evicted mid-walk).
const SNAPSHOT_WALK_ATTEMPTS = 3;

// listDirSnapshotWalk reads every page of the snapshot `first` came
// from. Returns null when the snapshot kept being rebuilt mid-walk.
async function listDirSnapshotWalk(
    projectID: string,
    sessionHash: string,
    path: string,
    first: BrowsePage,
): Promise<FileEntryDTO[] | null> {
    const out = [...first.entries];
    let page = first;
    let offset = 0;
    while (page.hasMore) {
        offset += LIST_DIR_AGENT_PAGE_MAX;
        page = await ListDirBrowse(projectID, sessionHash, path, {
            snapshot: first.snapshot,
            offset,
            limit: LIST_DIR_AGENT_PAGE_MAX,
        });
        // A rebuilt snapshot is a different point in time: its pages do
        // not continue the ones already read.
        if (!page.browse || page.snapshot !== first.snapshot) return null;
        out.push(...page.entries);
    }
    return out;
}

// ListDirAll pages through a whole directory. Use it for walks that
// must see every entry (folder download); interactive listings use
// ListDirBrowse so a huge directory renders one page right away.
//
// It walks a browse snapshot when the agent has them (#414): one
// directory read, one consistent view. A directory too large to
// snapshot, or an agent without snapshots, is walked with name-order
// cursors instead, which see every entry too. Never truncates: throws
// when the agent cannot page and its listing may be cut, or when the
// snapshot keeps being rebuilt mid-walk, rather than silently working
// from part of the directory.
export async function ListDirAll(
    projectID: string,
    sessionHash: string,
    path: string,
): Promise<FileEntryDTO[]> {
    for (let attempt = 0; attempt < SNAPSHOT_WALK_ATTEMPTS; attempt++) {
        const first = await ListDirBrowse(projectID, sessionHash, path, {
            limit: LIST_DIR_AGENT_PAGE_MAX,
        });
        if (!first.browse) {
            return listDirCursorWalk(projectID, sessionHash, path, first, "");
        }
        if (first.tooLarge) {
            const page = await ListDirPage(projectID, sessionHash, path);
            return listDirCursorWalk(projectID, sessionHash, path, page, "");
        }
        const all = await listDirSnapshotWalk(projectID, sessionHash, path, first);
        if (all) return all;
    }
    throw new Error(`${path}: the directory listing kept changing under the walk; try again`);
}

// ListDir keeps the desktop binding's signature and returns the first
// page only; eof is false when there is more (or may be more).
export async function ListDir(
    projectID: string,
    sessionHash: string,
    path: string,
    _offset: number,
    _limit: number,
): Promise<ListDirResult> {
    const page = await ListDirPage(projectID, sessionHash, path);
    return { entries: page.entries, total: page.entries.length, eof: page.complete };
}

export async function StatFile(projectID: string, sessionHash: string, path: string): Promise<FileEntryDTO> {
    const q = new URLSearchParams({ path });
    const resp = await apiJSON<{ entry?: V2FileEntry }>(
        fsURL(projectID, sessionHash, `stat?${q}`),
    );
    if (!resp.entry) throw new Error("stat: empty entry");
    return adaptEntry(resp.entry);
}

export async function DeleteFile(
    projectID: string,
    sessionHash: string,
    path: string,
    recursive: boolean,
): Promise<void> {
    const q = new URLSearchParams({ path, recursive: String(recursive) });
    await apiFetch(fsURL(projectID, sessionHash, `remove?${q}`), { method: "DELETE" });
}

export async function RenameFile(projectID: string, sessionHash: string, from: string, to: string): Promise<void> {
    const q = new URLSearchParams({ from, to });
    await apiFetch(fsURL(projectID, sessionHash, `rename?${q}`), { method: "POST" });
}

export async function Mkdir(
    projectID: string,
    sessionHash: string,
    path: string,
    parents: boolean,
    mode: number,
): Promise<void> {
    // v2 takes decimal mode (strconv.ParseUint base 10); callers pass a
    // numeric FileMode like 0o755, which stringifies to "493" — correct.
    const q = new URLSearchParams({ path, mkdirs: String(parents) });
    if (mode && mode !== 0) q.set("mode", String(mode));
    await apiFetch(fsURL(projectID, sessionHash, `mkdir?${q}`), { method: "POST" });
}

export async function Chmod(projectID: string, sessionHash: string, path: string, mode: number): Promise<void> {
    const q = new URLSearchParams({ path, mode: String(mode) });
    await apiFetch(fsURL(projectID, sessionHash, `mode?${q}`), { method: "PATCH" });
}

// UploadBrowserFile streams a File object directly (no synthetic token
// indirection), matching the signature the Wails binding produces for
// OS-drop callbacks. The React drop zone iterates dataTransfer.files and
// calls this per file.
//
// As of the upload-tracking rollout this is a thin wrapper around
// lib/file-upload, which PUTs once to /fs/upload (single fetch with
// the File as body — browser streams it without loading into memory)
// and creates a file_transfers row server-side so the upload shows
// in the transfers tab with progress + cancel.
import { uploadFile as streamingUploadFile } from "../lib/file-upload";

function splitDirAndName(p: string): { dir: string; name: string } {
    const i = p.lastIndexOf("/");
    if (i < 0) return { dir: "/", name: p };
    return { dir: p.slice(0, i) || "/", name: p.slice(i + 1) };
}

export async function UploadBrowserFile(
    projectID: string,
    sessionHash: string,
    remotePath: string,
    file: File,
): Promise<void> {
    const { dir, name } = splitDirAndName(remotePath);
    // Reuse the supplied filename even when it differs from
    // file.name — the caller may have rewritten the destination
    // (e.g. drop-into-subdir flows). Wrap into a fresh File so the
    // streaming upload's joinPath uses the right leaf name.
    const renamed = file.name === name
        ? file
        : new File([file], name, { type: file.type, lastModified: file.lastModified });
    await streamingUploadFile({
        projectId: projectID,
        agentId: sessionHash,
        remoteDir: dir,
        file: renamed,
    });
}

// ---------- Terminal (project-scoped /api/v1/projects/:pid/agents/:id/terminal/ws)
// The v2 browser terminal endpoint (internal/api/handler_terminal_v2.go)
// uses subprotocol "tty" and binary frames shaped [opcode byte][payload...]:
//   '0' = INPUT (c→s) / OUTPUT & STDERR (s→c)
//   '1' = RESIZE {columns,rows}  (c→s; also required as the FIRST frame)
//   '2' = TRANSFER: JSON about an rz or sz (see terminal/transfer.ts)
//   '3' = FILE DATA of such a transfer
//   '4' = SHELL (s→c): the shell that started, sent once before output
//
// An optional ?shell=<command> picks the shell (#485/#500); without it
// the server starts the host's per-OS default. A shell the agent cannot
// start closes the socket with a "shell_failed: …" reason.
//
// The server blocks on the first WS read and uses that resize frame to
// learn cols/rows before opening the agent-side PROCESS_OPEN stream —
// Terminal.tsx sends a ResizeTerminal() call synchronously after
// OpenTerminal resolves, which naturally satisfies that invariant.
//
// Auth: the route is gated by RequireAuthWS + project-RBAC, but
// browsers can't set Authorization on a WebSocket upgrade. We pass the
// JWT as a "Bearer.<jwt>" Sec-WebSocket-Protocol entry alongside "tty";
// the server picks it out for auth and only echoes "tty" back, so the
// auth sentinel is dropped before the live connection starts.

const OP_INPUT = 0x30; // '0'
const OP_RESIZE = 0x31; // '1'
const OP_TRANSFER = 0x32; // '2'
const OP_FILE_DATA = 0x33; // '3'
const OP_SHELL = 0x34; // '4'

interface Term {
    ws: WebSocket;
    closed: boolean;
}

const terminals = new Map<string, Term>();
let termSeq = 0;

function wsURL(path: string): string {
    const base = getServerURL();
    if (!base) throw new Error("no server URL set");
    return base.replace(/^http/, "ws") + path;
}

// terminalWsPath is the terminal endpoint for an agent; shell "" (the
// default) sends no ?shell= so the server picks the host's default.
export function terminalWsPath(projectID: string, sessionHash: string, shell = ""): string {
    const path =
        "/api/v1/projects/" + encodeURIComponent(projectID) +
        "/agents/" + encodeURIComponent(sessionHash) + "/terminal/ws";
    return shell ? path + "?shell=" + encodeURIComponent(shell) : path;
}

export async function OpenTerminal(projectID: string, sessionHash: string, shell = ""): Promise<string> {
    const termID = `t${++termSeq}`;
    const session = getSession();
    if (!session) throw new Error("not connected — log in first");
    const ws = new WebSocket(
        wsURL(terminalWsPath(projectID, sessionHash, shell)),
        ["tty", "Bearer." + session.sessionToken],
    );
    ws.binaryType = "arraybuffer";

    const term: Term = { ws, closed: false };
    terminals.set(termID, term);

    // Bytes are file data, anything else a message about the transfer.
    const sendTransfer: SendTransfer = (message) => {
        if (term.closed) return;
        const isData = message instanceof Uint8Array;
        const payload = isData ? message : new TextEncoder().encode(JSON.stringify(message));
        sendFrame(term, isData ? OP_FILE_DATA : OP_TRANSFER, payload);
    };

    ws.addEventListener("message", (ev) => {
        if (!(ev.data instanceof ArrayBuffer)) return;
        const buf = new Uint8Array(ev.data);
        if (buf.length === 0) return;
        const op = buf[0];
        const payload = buf.subarray(1);
        switch (op) {
            case 0x30: // OUTPUT / STDERR → base64-encode to match the desktop
                // Wails contract (Terminal.tsx does atob(b64)).
                emitEvent(`terminal:output:${termID}`, uint8ToBase64(payload));
                break;
            case OP_SHELL:
                emitEvent(`terminal:shell:${termID}`, new TextDecoder().decode(payload));
                break;
            case OP_TRANSFER:
                emitEvent(`terminal:transfer:${termID}`, JSON.parse(new TextDecoder().decode(payload)), sendTransfer);
                break;
            case OP_FILE_DATA:
                emitEvent(`terminal:transfer:${termID}`, payload, sendTransfer);
                break;
            // Other opcodes (title, prefs) aren't emitted by the v2 handler.
        }
    });

    ws.addEventListener("close", (ev) => {
        if (term.closed) return;
        term.closed = true;
        terminals.delete(termID);
        // A draining server (#438) closes with 1012 "connection_moved";
        // the reason lets the terminal say so.
        emitEvent(`terminal:closed:${termID}`, ev.reason);
    });

    ws.addEventListener("error", () => {
        // close handler fires next; nothing special to do.
    });

    // Wait for open or error before returning — matches desktop's contract
    // that OpenTerminal's Promise resolves when the session is ready.
    await new Promise<void>((resolve, reject) => {
        ws.addEventListener("open", () => resolve(), { once: true });
        ws.addEventListener("error", () => reject(new Error("terminal ws failed to open")), {
            once: true,
        });
    });

    return termID;
}

function sendFrame(t: Term, op: number, payload: ArrayLike<number>) {
    const frame = new Uint8Array(1 + payload.length);
    frame[0] = op;
    frame.set(payload, 1);
    t.ws.send(frame);
}

export async function SendTerminalInput(termID: string, data: number[]): Promise<void> {
    const t = terminals.get(termID);
    if (!t || t.closed) return;
    sendFrame(t, OP_INPUT, data);
}

export async function ResizeTerminal(termID: string, cols: number, rows: number): Promise<void> {
    const t = terminals.get(termID);
    if (!t || t.closed) return;
    sendFrame(t, OP_RESIZE, new TextEncoder().encode(JSON.stringify({ Columns: cols, Rows: rows })));
}

export async function CloseTerminal(termID: string): Promise<void> {
    const t = terminals.get(termID);
    if (!t) return;
    t.closed = true;
    t.ws.close();
    terminals.delete(termID);
}

// Local utility — base64-encode a Uint8Array (Terminal.tsx decodes via atob).
function uint8ToBase64(bytes: Uint8Array): string {
    let binary = "";
    for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]);
    return btoa(binary);
}
