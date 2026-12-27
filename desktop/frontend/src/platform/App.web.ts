// What the pages do with a host's files and terminals, over REST and WebSocket, in the
// browser and in the desktop app. The session is that of lib/auth.

import { toast } from "sonner";

import { WAIT } from "@/lib/answer";
import { fileBlob } from "@/lib/file-download";
import { getActiveServerId } from "@/lib/servers";
import { whileDownloading } from "@/lib/staleCode";
import { CONNECTION_LOST } from "@/lib/terminalClose";
import { authFetch, authJSON, getSession } from "../lib/auth";
import { foreignPage } from "../lib/liveConnections";
import type { SendTransfer } from "../terminal/transfer";
import { emitEvent } from "./runtime.web";

// ---------- HTTP helpers ------------------------------------------------

// A host does it.
async function apiFetch(path: string, init: RequestInit = {}): Promise<Response> {
    return authFetch(path, { waitMs: WAIT.host, ...init });
}
async function apiJSON<T>(path: string, init?: RequestInit): Promise<T> {
    return authJSON<T>(path, { waitMs: WAIT.host, ...init });
}

function getServerURL(): string {
    const s = getSession();
    if (!s) throw new Error(t("common:error.notConnected"));
    return s.serverURL;
}

// ---------- Files -------------------------------------------------------
// Pages still call PickFileToUpload → upload path → UploadFile(path). In a
// browser there are no real paths, so we stash the user-picked File in a
// Map keyed by a synthetic "web-file://N/<name>" token and return that token
// as the path; its basename is the file's name. UploadFile looks the File up
// and streams it to the server. Downloads trigger a browser download via a blob URL.

let uploadCounter = 0;
const pendingUploads = new Map<string, File>();
const pendingDownloadNames = new Map<string, string>();

export async function PickFileToUpload(_title?: string): Promise<string> {
    const f = await pickFile();
    if (!f) return "";
    const id = `web-file://${++uploadCounter}/${f.name}`;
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

// PickDirectoryToSave has no native equivalent that's available across browsers (the File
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

// WriteFile replaces the file with data. The caller knows what is there.
export async function WriteFile(
    projectID: string,
    sessionHash: string,
    path: string,
    data: Uint8Array<ArrayBuffer>,
): Promise<void> {
    await uploadFile({ projectId: projectID, agentId: sessionHash, path, file: new File([data], path.split("/").pop()!) });
}

export async function DownloadFile(
    projectID: string,
    sessionHash: string,
    remotePath: string,
    localPath: string,
): Promise<void> {
    return whileDownloading(() => downloadFile(projectID, sessionHash, remotePath, localPath));
}

/** Says that a download waits for the server, until it goes on or fails. */
function tellWaiting(text: "common:download.goesOn" | "common:download.startsAgain", name: string) {
    const id = `download-waits:${++uploadCounter}`;
    return (waits: boolean) => {
        if (waits) toast.loading(t(text, { name }), { id });
        else toast.dismiss(id);
    };
}

async function downloadFile(projectID: string, sessionHash: string, remotePath: string, localPath: string): Promise<void> {
    const name = pendingDownloadNames.get(localPath) || "download.bin";
    pendingDownloadNames.delete(localPath);

    // v2 fs/read streams the whole file in a single HTTP response when
    // offset=0 & length=0 — the server sets Content-Length on full
    // downloads so the browser gets a proper progress bar.
    const q = new URLSearchParams({ path: remotePath, offset: "0", length: "0" });
    const serverId = getActiveServerId();
    if (!serverId) throw new Error(t("common:error.notLoggedIn"));
    const blob = await fileBlob(serverId, fsURL(projectID, sessionHash, `read?${q}`), tellWaiting("common:download.goesOn", name));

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

// Downloads paths as an archive, see lib/archive-download. It resolves with the id of the
// transfer, which says whether files are missing in it.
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
): Promise<string> {
    if (remotePaths.length === 0) {
        throw new Error("DownloadArchive: empty selection");
    }
    const requested = (format || "tar.gz").toLowerCase() as ArchiveFormat;
    const filename = pendingDownloadNames.get(localPath) || `archive${extForFormat(requested)}`;
    pendingDownloadNames.delete(localPath);

    const { transferId } = await whileDownloading(() =>
        streamingDownloadArchive({
            projectId: projectID,
            agentId: sessionHash,
            paths: remotePaths,
            format: normalizeArchiveFormat(requested),
            filename,
            onWait: tellWaiting("common:download.startsAgain", filename),
        }),
    );
    return transferId;
}

function normalizeArchiveFormat(s: string): ArchiveFormat {
    if (s === "tar" || s === "tar.gz") return s;
    return "tar.gz";
}

function extForFormat(f: ArchiveFormat): string {
    switch (f) {
        case "tar":
            return ".tar";
        default:
            return ".tar.gz";
    }
}

// UploadFile resolves with false if the user keeps the file that is there.
export async function UploadFile(
    projectID: string,
    sessionHash: string,
    remotePath: string,
    localPath: string,
): Promise<boolean> {
    const f = pendingUploads.get(localPath);
    // i18n-ignore: a mistake in the code
    if (!f) throw new Error(`no pending upload for ${localPath} — did PickFileToUpload run?`);
    pendingUploads.delete(localPath);
    return UploadBrowserFile(projectID, sessionHash, remotePath, f);
}

// ---------- File management (list / stat / delete / rename / mkdir / chmod)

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

// The file type in a POSIX mode, as the plugins send it. Old agents send Go's os.FileMode,
// so both are understood; else folders would look like files.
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
                t("transfers:error.listingStopped", { path, n: out.length }),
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

// ListDirAll returns every entry of a folder, for what must see them all. A listing on
// screen uses ListDirBrowse.
//
// It walks a snapshot where the agent has them, else by name. It throws when the listing
// may be incomplete, rather than return a part.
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
    throw new Error(t("transfers:error.listingChanged", { path }));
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

// UploadBrowserFile sends a File, picked or dropped. It asks before it
// replaces one, and resolves with whether the file was sent.
import { uploadFile } from "../lib/file-upload";
import { pickFile } from "../lib/pickFile";
import { askReplace } from "../lib/uploadQuestions";
import { t } from "@/i18n";

export async function UploadBrowserFile(
    projectID: string,
    sessionHash: string,
    remotePath: string,
    file: File,
): Promise<boolean> {
    return uploadFile({ projectId: projectID, agentId: sessionHash, path: remotePath, file, confirmReplace: askReplace });
}

// The terminal's WebSocket (internal/api/handler_terminal_v2.go), subprotocol "tty", with
// binary frames of an opcode and a payload:
//
//   '0' input, or output
//   '1' {columns,rows}, which must be the first frame: the server waits for it
//       before it starts the shell
//   '2' JSON about an rz or sz (terminal/transfer.ts)
//   '3' data of such a transfer
//   '4' the shell that started, once, before any output
//   '6' after it, the user of the host that it runs as, if the role names one
//   '7' JSON for sharing the terminal: its ID, and the question what it shows
//
// ?shell= picks the shell, else the server does. If it does not start, the socket closes
// with "shell_failed: …".
//
// A browser cannot set Authorization here, so the token goes as a second subprotocol,
// "Bearer.<token>". The server answers only "tty".

const OP_INPUT = 0x30; // '0'
const OP_RESIZE = 0x31; // '1'
const OP_TRANSFER = 0x32; // '2'
const OP_FILE_DATA = 0x33; // '3'
const OP_SHELL = 0x34; // '4'
const OP_RECORDING = 0x35; // '5'
const OP_HOST_USER = 0x36; // '6'
const OP_SHARE = 0x37; // '7'

interface Term {
    ws: WebSocket;
    closed: boolean;
}

const terminals = new Map<string, Term>();
let termSeq = 0;

function wsURL(path: string): string {
    const base = getServerURL();
    if (!base) throw new Error(t("common:error.noServerUrl"));
    return base.replace(/^http/, "ws") + path;
}

// terminalWsPath is the terminal endpoint for an agent; shell "" (the
// default) sends no ?shell= so the server picks the usual one. container is
// the ID of the container to run it in, "" the host itself.
export function terminalWsPath(projectID: string, sessionHash: string, shell = "", container = ""): string {
    const path =
        "/api/v1/projects/" + encodeURIComponent(projectID) +
        "/agents/" + encodeURIComponent(sessionHash) + "/terminal/ws";
    const query = Object.entries({ shell, container }).flatMap(([name, value]) => (value ? `${name}=${encodeURIComponent(value)}` : []));
    return query.length ? `${path}?${query.join("&")}` : path;
}

export async function OpenTerminal(projectID: string, sessionHash: string, shell = "", container = ""): Promise<string> {
    const termID = `t${++termSeq}`;
    const session = getSession();
    if (!session) throw new Error(t("common:error.notConnected"));
    const ws = new WebSocket(
        wsURL(terminalWsPath(projectID, sessionHash, shell, container)),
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
            case 0x30: // OUTPUT / STDERR → base64-encode as Terminal.tsx
                // does atob(b64).
                emitEvent(`terminal:output:${termID}`, uint8ToBase64(payload));
                break;
            case OP_SHELL:
                emitEvent(`terminal:shell:${termID}`, new TextDecoder().decode(payload));
                break;
            case OP_RECORDING:
                emitEvent(`terminal:recording:${termID}`, new TextDecoder().decode(payload));
                break;
            case OP_SHARE:
                emitEvent(`terminal:share:${termID}`, JSON.parse(new TextDecoder().decode(payload)));
                break;
            case OP_HOST_USER:
                emitEvent(`terminal:hostUser:${termID}`, new TextDecoder().decode(payload));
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
        emitEvent(`terminal:closed:${termID}`, ev.reason || (ev.wasClean ? "" : CONNECTION_LOST));
    });

    ws.addEventListener("error", () => {
        // close handler fires next; nothing special to do.
    });

    // Wait for open or error before returning:
    // OpenTerminal's Promise resolves when the session is ready.
    await new Promise<void>((resolve, reject) => {
        ws.addEventListener("open", () => resolve(), { once: true });
        ws.addEventListener("error", () => reject(new Error(foreignPage(session.serverURL) ?? t("common:error.noTerminal"))), {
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

// SendTerminalScreen answers the question of that number: what the terminal shows, for a guest.
export async function SendTerminalScreen(termID: string, screen: number, data: string): Promise<void> {
    const t = terminals.get(termID);
    if (!t || t.closed) return;
    sendFrame(t, OP_SHARE, new TextEncoder().encode(JSON.stringify({ screen, data })));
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
    for (const byte of bytes) binary += String.fromCharCode(byte);
    return btoa(binary);
}
