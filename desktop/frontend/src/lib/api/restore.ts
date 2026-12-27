// Restoring a backup on a new server. Nobody is signed in: the server secret
// starts an upload, whose key does the rest.

import { fetchWithin } from "../answer";
import { ApiError, statusOf } from "../apiError";
import { refusedCredential } from "../auth";
import { wait, waitFor } from "../retryWait";
import { normaliseURL } from "../servers";
import type * as api from "./schema.gen";

export type Restore = api.RestoreJSON;

/** The upload of one backup to one server. */
export interface RestoreUpload {
    server: string;
    key: string;
    file: File;
    partSize: number;
}

async function request(url: string, init: RequestInit, key?: string): Promise<Response> {
    const headers = new Headers(init.headers);
    if (key) headers.set("Authorization", `Bearer ${key}`);
    return fetchWithin(url, { ...init, headers }, async (r) => {
        if (!r.ok) throw new ApiError(r.status, await r.text());
        return r;
    });
}

const path = (server: string) => `${normaliseURL(server)}/api/v1/setup/restore`;

const json = (body: object): RequestInit => ({
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
});

/** A wrong secret is an InvalidCredentialsError. */
export async function startRestore(server: string, secret: string, file: File): Promise<RestoreUpload> {
    // i18n-ignore: the form goes by the class of the error
    const r = await request(path(server), json({ secret, size: file.size })).catch(refusedCredential(401, "Wrong server secret"));
    const { key, part_size } = (await r.json()) as api.RestoreKeyJSON;
    return { server, key, file, partSize: part_size };
}

export async function getRestore({ server, key }: RestoreUpload, signal?: AbortSignal): Promise<Restore> {
    return (await request(path(server), { signal }, key)).json();
}

/** The answer has a `problem` if the password is wrong. */
export async function unlockRestore({ server, key }: RestoreUpload, password: string): Promise<Restore> {
    return (await request(`${path(server)}/unlock`, json({ password }), key)).json();
}

export async function confirmRestore({ server, key }: RestoreUpload): Promise<Restore> {
    return (await request(`${path(server)}/confirm`, { method: "POST" }, key)).json();
}

export async function cancelRestore({ server, key }: RestoreUpload): Promise<void> {
    await request(path(server), { method: "DELETE" }, key);
}

/** A failure that another try may not have: no connection, or a busy server or proxy. */
function passes(e: unknown): boolean {
    const status = statusOf(e);
    return status === undefined ? !(e instanceof DOMException) : status === 408 || status === 429 || status >= 500 && status !== 507;
}

interface SendOptions {
    /** Where to stop, in bytes. */
    until: number;
    signal: AbortSignal;
    onProgress: (sent: number) => void;
    /** Whether the server cannot be reached at the moment. */
    onWaiting: (waiting: boolean) => void;
}

/** sendParts sends the file from where the server is, and goes on after a break. */
export async function sendParts(up: RestoreUpload, { until, signal, onProgress, onWaiting }: SendOptions): Promise<Restore> {
    let tries = 0;
    for (let now: Restore | undefined; ; ) {
        try {
            now ??= await getRestore(up, signal);
            onProgress(now.received);
            if (now.state !== "uploading" || now.received >= until) return now;
            const part = up.file.slice(now.received, now.received + up.partSize);
            now = await (await request(`${path(up.server)}/part?offset=${now.received}`, { method: "PUT", body: part, signal }, up.key)).json();
            tries = 0;
            onWaiting(false);
        } catch (e) {
            signal.throwIfAborted();
            now = undefined; // the part may have arrived
            // The answer to the last try was lost.
            if (e instanceof ApiError && e.code === "upload_position") continue;
            if (!passes(e)) throw e;
            // A file that was changed or moved cannot be read again.
            await up.file.slice(0, 1).arrayBuffer();
            tries += 1;
            onWaiting(true);
            await wait(waitFor(tries), signal);
        }
    }
}
