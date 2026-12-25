// upload-parts.ts: sends a file to a host in parts, and goes on after a
// lost connection, a restarted server or agent, and a reload of the page
// (#565, docs/design/resumable-upload.md). The server says after every
// part where the next one starts.

import { authFetchOn } from "./auth";
import { waitFor } from "./retryWait";
import { type Sender, asSender } from "./upload-senders";
import { ApiError } from "./apiError";
import { t } from "@/i18n";

/** Answer of the routes under /fs/uploads. */
export interface UploadStatus {
    transfer_id: string;
    /** running until the upload has ended. */
    status: "pending" | "running" | "done" | "failed" | "canceled";
    state?: "open" | "finishing" | "target_changed";
    /** Why the last finish, or the whole upload, failed. */
    error?: string;
    size: number;
    part_size?: number;
    /** So many bytes are on the host. */
    received: number;
    /** Their checksum in hex, see chainOf. */
    chain?: string;
    target?: UploadTarget;
}

/** The file that an upload would replace. */
export interface UploadTarget {
    size: number;
    modified_at: string;
    /** The path is a link, and this is the file that would be replaced. */
    link_to?: string;
}

export interface ReplaceQuestion {
    path: string;
    target?: UploadTarget;
    /** It appeared or changed while the upload ran. */
    changed: boolean;
}

export interface UploadContext {
    /** The server it started on: the user may switch to another. */
    serverId: string;
    projectId: string;
    agentId: string;
    /** Absolute path on the host. */
    path: string;
    /** Instead of path, which is then only shown: the server puts them together
     *  and checks the name, which may have folders. */
    place?: { folder: string; name: string; drop_ticket?: string };
    /** Instead of path: an upload of this user that has ended, for the same file. */
    again?: string;
    file: File;
    /** The transfer, once it has begun, and then how much is on the host. */
    onProgress?: (transferId: string, received: number) => void;
    /** Whether to replace the file that is there. Without it: yes. */
    confirmReplace?: (q: ReplaceQuestion) => Promise<boolean>;
    /** Stops this page's sending; the upload can go on later. */
    signal?: AbortSignal;
}

type Unsent = Omit<UploadContext, "file"> & { file?: File };

const jsonHeaders = { "Content-Type": "application/json" };

/** The URL of a file route of the host. */
export function fsPath(c: { projectId: string; agentId: string }, suffix: string): string {
    return `/api/v1/projects/${encodeURIComponent(c.projectId)}/agents/${encodeURIComponent(c.agentId)}/fs/${suffix}`;
}

async function call(c: Unsent, suffix: string, init: RequestInit = {}): Promise<UploadStatus> {
    const r = await authFetchOn(c.serverId, fsPath(c, suffix), { ...init, signal: c.signal });
    return (await r.json()) as UploadStatus;
}

/** The file at the path. Where the host does not tell, the write will: that
 *  also refuses a link that leads to no file, of which stat has the target. */
export async function existingFile(c: Unsent): Promise<UploadTarget | undefined> {
    try {
        const r = await authFetchOn(c.serverId, fsPath(c, `stat?path=${encodeURIComponent(c.path)}`), { signal: c.signal });
        const { entry, link_to } = (await r.json()) as {
            entry?: { size?: number; mtime_unix_nano?: number; symlink_target?: string };
            link_to?: string;
        };
        if (!entry || entry.symlink_target) return undefined;
        const target = { size: entry.size ?? 0, modified_at: new Date((entry.mtime_unix_nano ?? 0) / 1e6).toISOString() };
        return link_to ? { ...target, link_to } : target;
    } catch {
        c.signal?.throwIfAborted();
        return undefined;
    }
}

/** Whether to replace a file that appeared or changed during the upload. */
async function confirmChanged(c: Unsent, target?: UploadTarget): Promise<boolean> {
    if (!c.confirmReplace) return true;
    const link_to = (await existingFile(c))?.link_to;
    return c.confirmReplace({ path: c.path, target: target && link_to ? { ...target, link_to } : target, changed: true });
}

const uploadURL = (id: string) => `uploads/${encodeURIComponent(id)}`;

/**
 * Sends the file as a new upload. Resolves with whether it is on the
 * host: false if the user keeps the file that is there. Rejects with
 * the server's needs_agent_upgrade, or a 404 with path, where only a
 * single request works.
 */
export async function uploadInParts(c: UploadContext): Promise<boolean> {
    const start = (replace: boolean) =>
        call(c, "uploads", {
            method: "POST",
            headers: jsonHeaders,
            body: JSON.stringify({
                ...(c.again ? { again: c.again } : (c.place ?? { path: c.path })),
                size: c.file.size,
                file_name: c.file.name,
                mkdirs: true,
                replace,
            }),
        });
    let st: UploadStatus;
    try {
        st = await start(!c.confirmReplace);
    } catch (e) {
        if (!(e instanceof ApiError) || e.code !== "already_exists") throw e;
        if (!(await c.confirmReplace?.({ path: c.path, target: e.body.target, changed: false }))) return false;
        st = await start(true);
    }
    return asSender(st.transfer_id, (sender) => drive(c, st, sender));
}

/**
 * Goes on with an upload of this user, after a reload of the page say,
 * once it is sure that file is the one that was sent so far. All of it
 * may have been sent: then no file is needed.
 */
export async function continueUpload(c: Unsent, transferId: string): Promise<boolean> {
    return asSender(transferId, async (sender) => {
        sender.show("comparing");
        const st = await call(c, uploadURL(transferId));
        if (c.file && st.status === "running") {
            const same =
                c.file.size === st.size &&
                (st.received === 0 || (await chainOf(c.file, st.received, st.part_size!, c.signal)) === st.chain);
            if (!same) throw new Error(t("transfers:error.otherFile"));
        }
        sender.show("sending");
        return drive(c, st, sender);
    });
}

const hex = (b: Uint8Array) => Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");

/**
 * The server's checksum of the first `end` bytes of a file: from 32 zero
 * bytes on, for each part SHA-256(checksum before + SHA-256(part)).
 */
export async function chainOf(file: Blob, end: number, partSize: number, signal?: AbortSignal): Promise<string> {
    // Browsers have it only on https:// and localhost.
    if (!globalThis.crypto?.subtle) {
        throw new Error(t("transfers:error.needsHttps"));
    }
    let chain = new Uint8Array(32);
    for (let at = 0; at < end; at += partSize) {
        signal?.throwIfAborted();
        const part = await crypto.subtle.digest("SHA-256", await file.slice(at, Math.min(at + partSize, end)).arrayBuffer());
        const both = new Uint8Array(64);
        both.set(chain);
        both.set(new Uint8Array(part), 32);
        chain = new Uint8Array(await crypto.subtle.digest("SHA-256", both));
    }
    return hex(chain);
}

// How often to ask whether the host has checked the file.
const FINISH_POLL_MS = 1_000;
// Tries in a row for what may be a passing fault of the server or host.
const FAULT_TRIES = 6;
const FINISH_TRIES = 3;
// How often a paused upload looks whether it was canceled.
const PAUSED_POLL_MS = 60_000;

/** drive takes the upload from st to its end. */
async function drive(c: Unsent, st: UploadStatus, sender: Sender): Promise<boolean> {
    const url = uploadURL(st.transfer_id);
    const status = () => call(c, url);
    const finish = (replace: boolean) =>
        call(c, `${url}/finish`, { method: "POST", headers: jsonHeaders, body: JSON.stringify({ replace }) });
    let failures = 0; // in a row
    let finishes = 0;
    let kept = false; // the file that is there

    // One step on from st.
    const step = async (): Promise<UploadStatus> => {
        if (!sender.stopped) sender.show("sending");
        if (st.state === "finishing") {
            await sender.sleep(FINISH_POLL_MS, c.signal);
            return status();
        }
        if (st.state === "target_changed") {
            if (await confirmChanged(c, st.target)) return finish(true);
            const project = `/api/v1/projects/${encodeURIComponent(c.projectId)}`;
            await authFetchOn(c.serverId, `${project}/transfers/${encodeURIComponent(st.transfer_id)}/cancel`, { method: "POST" });
            kept = true;
            return status();
        }
        if (st.received < st.size) {
            if (sender.stopped) {
                sender.show("paused");
                await sender.sleep(PAUSED_POLL_MS, c.signal);
                return status();
            }
            if (!c.file) throw new Error(t("transfers:error.noFile"));
            await checkReadable(c.file);
            return call(c, `${url}?offset=${st.received}&chain=${st.chain}`, {
                method: "PUT",
                headers: { "Content-Type": "application/octet-stream" },
                body: c.file.slice(st.received, st.received + st.part_size!),
            });
        }
        if (finishes > 0) {
            // The host could not finish it. That may pass, as a lost link does.
            if (finishes >= FINISH_TRIES) throw new Error(st.error || t("transfers:error.notFinished"));
            await sender.sleep(waitFor(finishes), c.signal);
        }
        if (c.file && finishes === 0 && readsOn() && (await chainOf(c.file, st.size, st.part_size!, c.signal)) !== st.chain) {
            throw new Error(t("transfers:error.fileGone"));
        }
        finishes++;
        return finish(false);
    };

    c.onProgress?.(st.transfer_id, st.received);
    while (st.status === "running") {
        try {
            st = await step();
            failures = 0;
            c.onProgress?.(st.transfer_id, st.received);
        } catch (e) {
            c.signal?.throwIfAborted();
            failures++;
            if (c.file) await checkReadable(c.file);
            if (!passing(e, failures)) throw e;
            st = await resync(c, sender, status, failures, e);
        }
    }
    if (st.status === "done") return true;
    if (kept) return false;
    throw new Error(st.status === "canceled" ? t("transfers:error.canceled") : st.error || t("transfers:error.failed"));
}

/** resync asks where the upload is after the error e, until it knows. */
async function resync(c: Unsent, sender: Sender, status: () => Promise<UploadStatus>, tries: number, e: unknown): Promise<UploadStatus> {
    for (;;) {
        // These say that the position is another one: nothing to wait for.
        const moved = e instanceof ApiError && (e.code === "upload_position" || e.code === "gone");
        if (!moved || tries > 1) {
            sender.show(e instanceof ApiError && e.code === "offline" ? "no-host" : "no-connection");
            await sender.sleep(waitFor(tries), c.signal);
        }
        try {
            return await status();
        } catch (next) {
            c.signal?.throwIfAborted();
            tries++;
            if (!passing(next, tries)) throw next;
            e = next;
        }
    }
}

/** Whether an error may go away by itself: then the upload waits. */
function passing(e: unknown, tries: number): boolean {
    // fetch has no other error for a lost connection.
    if (e instanceof TypeError) return true;
    if (!(e instanceof ApiError)) return false;
    switch (e.code) {
        case "offline":
        case "timeout":
        case "unavailable":
        case "rate_limited":
            return true;
        case "not_found":
            // An older replica, while the server is being upgraded.
            return e.body.path !== undefined;
        case "upload_position":
        case "gone":
        case "internal":
        case "upstream":
            return tries < FAULT_TRIES;
        case undefined:
            // A proxy whose server is away.
            return e.status >= 502 && e.status <= 504;
        default:
            return false;
    }
}

// Firefox reads on in a file that changed on disk: what has arrived may be a
// part of the old one and a part of the new. Other browsers refuse to.
const readsOn = () => navigator.userAgent.includes("Firefox/");

/** A file that changed on disk may fail like a lost connection. */
async function checkReadable(file: File): Promise<void> {
    if (file.size === 0) return;
    const last = await file.slice(-1).arrayBuffer().catch(() => undefined);
    if (!last?.byteLength) throw new Error(t("transfers:error.fileGone"));
}
