// Downloads an archive that the agent builds, as a stream: to disk through the File System
// Access API where that exists, else through a blob URL, so that a large folder need not
// fit into memory. An AbortSignal cancels it.
//
// It returns the X-Transfer-Id, by which the WebSocket events name this download.

import { WAIT } from "./answer";
import { authFetch } from "./auth";
import { DOWNLOAD_TRIES } from "./file-download";
import { mayPass } from "./mayPass";
import { waitFor } from "./retryWait";
import { listTransfers } from "./transfers";
import { type Sender, endDownload, startDownload, waitsFor } from "./upload-senders";
import { t } from "@/i18n";

export type ArchiveFormat = "tar" | "tar.gz";

export interface DownloadArchiveOptions {
    projectId: string;
    agentId: string;
    paths: string[];
    format: ArchiveFormat;
    filename: string;
    followSymlinks?: boolean;
    compressionLevel?: number;
    /**
     * Called as bytes flow through. `total` is 0 when the server didn't
     * supply a length header (e.g. scan failed). `received` is
     * monotonically nondecreasing.
     */
    onProgress?: (received: number, total: number) => void;
    /**
     * AbortSignal — when fired aborts the underlying fetch and the
     * write-to-disk pipeline. The returned promise rejects with the
     * abort reason.
     */
    signal?: AbortSignal;
    /** Hears when it waits to start again, and when it has. */
    onWait?: (waits: boolean) => void;
}

export interface DownloadArchiveResult {
    transferId: string;
    bytesWritten: number;
}

interface ShowSaveFilePickerOptions {
    suggestedName?: string;
    types?: Array<{
        description: string;
        accept: Record<string, string[]>;
    }>;
}

interface FileSystemFileHandleLike {
    createWritable(): Promise<FileSystemWritableFileStreamLike>;
}

interface FileSystemWritableFileStreamLike {
    write(chunk: BufferSource | Blob | string): Promise<void>;
    truncate(size: number): Promise<void>;
    close(): Promise<void>;
    abort(reason?: unknown): Promise<void>;
}

type ShowSaveFilePicker = (
    opts?: ShowSaveFilePickerOptions,
) => Promise<FileSystemFileHandleLike>;

function getShowSaveFilePicker(): ShowSaveFilePicker | undefined {
    if (typeof window === "undefined") return undefined;
    const fn = (window as unknown as { showSaveFilePicker?: ShowSaveFilePicker })
        .showSaveFilePicker;
    return typeof fn === "function" ? fn : undefined;
}

function mimeForFormat(format: ArchiveFormat): string {
    switch (format) {
        case "tar":
            return "application/x-tar";
        case "tar.gz":
            return "application/gzip";
    }
}

function extForFormat(format: ArchiveFormat): string {
    switch (format) {
        case "tar":
            return ".tar";
        case "tar.gz":
            return ".tar.gz";
    }
}

async function pickWritable(
    filename: string,
    format: ArchiveFormat,
): Promise<FileSystemWritableFileStreamLike | null> {
    const showSave = getShowSaveFilePicker();
    if (!showSave) return null;
    try {
        const handle = await showSave({
            suggestedName: filename,
            types: [
                {
                    description: format,
                    accept: { [mimeForFormat(format)]: [extForFormat(format)] },
                },
            ],
        });
        return await handle.createWritable();
    } catch (err) {
        // User dismissed the picker — surface as an abort so callers
        // can distinguish "save canceled" from "transfer failed".
        if ((err as { name?: string }).name === "AbortError") {
            throw err;
        }
        // Other errors (insecure context, permission policy) fall
        // back to the blob URL path.
        return null;
    }
}

function triggerBlobDownload(blob: Blob, filename: string): void {
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    a.dataset.testArchiveDownload = "1";
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    setTimeout(() => URL.revokeObjectURL(url), 1_000);
}

// So often a broken download starts again: each time it is the whole archive.
const RESTARTS = 3;

/** The connection broke while the archive came. */
class Broken extends Error {
    constructor(readonly why: unknown, readonly transferId: string) {
        super(String(why));
    }
}

/**
 * downloadArchive POSTs to /fs/archive and streams the response body to
 * disk (or memory, then to disk via blob URL). Resolves on a clean EOF;
 * rejects on HTTP error, abort, or write failure. An archive cannot go on in the
 * middle, so after a broken connection it starts again.
 */
export async function downloadArchive(opts: DownloadArchiveOptions): Promise<DownloadArchiveResult> {
    let sink: Sink | undefined;
    let next: Response | undefined;
    const openSink = async () => {
        if (sink) await sink.clear();
        return (sink ??= new Sink(await pickWritable(opts.filename, opts.format)));
    };
    try {
        for (let restarts = 0; ; restarts++) {
            try {
                const result = await receive(opts, next ?? (await start(opts)), openSink);
                await sink?.save(opts);
                return result;
            } catch (e) {
                if (!(e instanceof Broken)) throw e;
                if (!e.transferId || restarts >= RESTARTS || opts.signal?.aborted) throw e.why;
                next = await afterBreak(opts, e);
            }
        }
    } catch (e) {
        opts.onWait?.(false);
        await sink?.drop(e);
        throw e;
    }
}

const projectPath = (o: DownloadArchiveOptions) => `/api/v1/projects/${encodeURIComponent(o.projectId)}`;

function start(opts: DownloadArchiveOptions): Promise<Response> {
    const body: Record<string, unknown> = {
        paths: opts.paths,
        format: opts.format,
    };
    if (opts.followSymlinks) body.follow_symlinks = true;
    if (opts.compressionLevel) body.compression_level = opts.compressionLevel;
    return authFetch(`${projectPath(opts)}/agents/${encodeURIComponent(opts.agentId)}/fs/archive`, {
        method: "POST",
        waitMs: WAIT.none,
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
        signal: opts.signal,
    });
}

/** The answer to the next try, once the server and the host are back. */
async function afterBreak(opts: DownloadArchiveOptions, { why, transferId }: Broken): Promise<Response> {
    const shown = startDownload(transferId);
    try {
        opts.onWait?.(true);
        shown.show(waitsFor(why));
        await shown.sleep(waitFor(1), opts.signal);
        await notCanceled(opts, transferId, shown);
        const r = await untilAnswered(() => start(opts), shown, opts.signal);
        opts.onWait?.(false);
        return r;
    } finally {
        endDownload(transferId);
    }
}

/** Asks for what until the server answers and the host is back. */
async function untilAnswered<T>(what: () => Promise<T>, shown: Sender, signal?: AbortSignal): Promise<T> {
    for (let tries = 1; ; tries++) {
        try {
            return await what();
        } catch (e) {
            if (signal?.aborted || tries > DOWNLOAD_TRIES || !mayPass(e, tries)) throw e;
            shown.show(waitsFor(e));
        }
        await shown.sleep(waitFor(tries), signal);
    }
}

/** A download that somebody canceled breaks in the same way. */
async function notCanceled(opts: DownloadArchiveOptions, transferId: string, shown: Sender): Promise<void> {
    const { items } = await untilAnswered(() => listTransfers(opts.projectId, { direction: "download" }), shown, opts.signal);
    // One whose connection broke has another message.
    const it = items.find(({ id }) => id === transferId);
    if (it?.status === "canceled" && it.error_message === "canceled") throw new Error(t("common:download.canceled"));
}

/** Where the archive goes: to disk, or into memory and then to disk. */
class Sink {
    #chunks: Uint8Array[] = [];

    constructor(readonly writable: FileSystemWritableFileStreamLike | null) {}

    async write(chunk: Uint8Array): Promise<void> {
        if (this.writable) await this.writable.write(chunk as Uint8Array<ArrayBuffer>);
        else this.#chunks.push(chunk);
    }

    async clear(): Promise<void> {
        this.#chunks = [];
        await this.writable?.truncate(0);
    }

    async save({ filename, format }: DownloadArchiveOptions): Promise<void> {
        if (this.writable) await this.writable.close();
        else triggerBlobDownload(new Blob(this.#chunks as BlobPart[], { type: mimeForFormat(format) }), filename);
    }

    async drop(why: unknown): Promise<void> {
        await this.writable?.abort(why).catch(() => {});
    }
}

async function receive(opts: DownloadArchiveOptions, resp: Response, openSink: () => Promise<Sink>): Promise<DownloadArchiveResult> {
    const transferId = resp.headers.get("X-Transfer-Id") || "";
    const total = Number(resp.headers.get("X-Total-Bytes") || resp.headers.get("Content-Length")) || 0;
    // Some test runners return a Response without a stream body.
    if (!resp.body) return { transferId, bytesWritten: 0 };

    const sink = await openSink();
    let received = 0;
    const tell = () => opts.onProgress?.(received, Math.max(total, received));
    for await (const chunk of untilAborted(resp.body.getReader(), transferId, opts.signal)) {
        received += chunk.byteLength;
        await sink.write(chunk);
        tell();
    }
    // So that the page sees 100 % even when nothing came.
    tell();
    return { transferId, bytesWritten: received };
}

/** The chunks of reader. The signal is watched here too, as not every body forwards it. */
async function* untilAborted(reader: ReadableStreamDefaultReader<Uint8Array>, transferId: string, signal?: AbortSignal) {
    const onAbort = () => void reader.cancel(signal?.reason).catch(() => {});
    if (signal?.aborted) onAbort();
    signal?.addEventListener("abort", onAbort, { once: true });
    try {
        for (;;) {
            signal?.throwIfAborted();
            const { done, value } = await reader.read().catch((e: unknown) => {
                throw new Broken(e, transferId);
            });
            // A canceled reader says that it is done.
            signal?.throwIfAborted();
            if (done) return;
            if (value.byteLength > 0) yield value;
        }
    } finally {
        signal?.removeEventListener("abort", onAbort);
    }
}
