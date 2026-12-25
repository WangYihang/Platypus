// file-upload.ts: puts a file from the browser on a host. Every upload of
// the UI goes through uploadFile: the button, drag and drop, the editor.
//
// A file of more than one part goes in parts, which survive a lost
// connection (upload-parts.ts). A smaller one, and any file for an agent
// or server too old for parts, goes in one request. Progress shows in the
// transfers drawer: the server reports it.

import { ApiError } from "./apiError";
import { authFetchOn } from "./auth";
import { getActiveServerId } from "./servers";
import { whileUploading } from "./upload-senders";
import { type UploadContext, existingFile, fsPath, uploadInParts } from "./upload-parts";
import { t } from "@/i18n";

/** The server's part size. */
const ONE_REQUEST_MAX = 8 * 1024 * 1024;

/** checkBytesWritten throws unless the host wrote all sent bytes. */
function checkBytesWritten(written: number | undefined, sent: number): void {
    if (written !== sent) {
        throw new Error(t("transfers:error.incomplete", { written: written ?? 0, sent }));
    }
}

/**
 * uploadFile resolves with whether the file is on the host: false if
 * confirmReplace answered no. Missing directories are created.
 */
export async function uploadFile(opts: Omit<UploadContext, "serverId">): Promise<boolean> {
    const serverId = getActiveServerId();
    if (!serverId) throw new Error(t("common:error.notLoggedIn"));
    return whileUploading(() => upload({ ...opts, serverId }));
}

async function upload(c: UploadContext): Promise<boolean> {
    // These the server has to know from the start.
    if (c.place || c.again) return uploadInParts(c);
    if (c.file.size > ONE_REQUEST_MAX) {
        try {
            return await uploadInParts(c);
        } catch (e) {
            if (!needsOneRequest(e)) throw e;
        }
    }
    if (c.confirmReplace) {
        const target = await existingFile(c);
        if (target && !(await c.confirmReplace({ path: c.path, target, changed: false }))) return false;
    }
    await uploadAtOnce(c);
    return true;
}

// The agent is too old for parts, or the server has no route for them.
const needsOneRequest = (e: unknown) =>
    e instanceof ApiError && (e.code === "needs_agent_upgrade" || (e.status === 404 && e.body.path !== undefined));

async function uploadAtOnce(c: UploadContext): Promise<void> {
    // encodeURIComponent, not URLSearchParams: a space is %20 here as in
    // the other paths, and a "+" stays one.
    const qs = `path=${encodeURIComponent(c.path)}&total_bytes=${c.file.size}&mkdirs=true`;
    const r = await authFetchOn(c.serverId, fsPath(c, `upload?${qs}`), {
        method: "PUT",
        headers: { "Content-Type": "application/octet-stream" },
        body: c.file,
        signal: c.signal,
    });
    let body: { bytes_written?: number } = {};
    try {
        body = await r.json();
    } catch {
        // No JSON: the check below fails, nothing confirmed the bytes.
    }
    checkBytesWritten(body.bytes_written, c.file.size);
}
