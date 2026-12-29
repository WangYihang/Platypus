import { statusOf } from "../apiError";
import { authFetch, authJSON } from "../auth";
import type * as api from "./schema.gen";

// Mirrors handler_recordings.go. Every interactive shell opened via
// the v2 terminal endpoint is captured to an asciinema v2 cast file;
// the row metadata flows through here so RecordingsPage can list,
// preview, and manage them.

export type RecordingStatus = api.RecordingView["status"];

export type RecordingKind = api.RecordingView["kind"];

export type TerminalRecording = api.RecordingView;

export interface ListRecordingsOpts {
    cursor?: string;
    limit?: number;
    hostId?: string;
    userId?: string;
    agentId?: string;
    status?: RecordingStatus | "";
    kind?: RecordingKind;
    q?: string;
    /** "started_at", "duration" or "size"; without it the newest are first. */
    sort?: string;
    desc?: boolean;
}

export type ListRecordingsResponse = api.RecordingPage;

export async function listRecordings(
    pid: string,
    opts: ListRecordingsOpts = {},
): Promise<ListRecordingsResponse> {
    const p = new URLSearchParams();
    if (opts.cursor) p.set("cursor", opts.cursor);
    if (opts.limit) p.set("limit", String(opts.limit));
    if (opts.hostId) p.set("host_id", opts.hostId);
    if (opts.userId) p.set("user_id", opts.userId);
    if (opts.agentId) p.set("agent_id", opts.agentId);
    if (opts.status) p.set("status", opts.status);
    if (opts.kind) p.set("kind", opts.kind);
    if (opts.q) p.set("q", opts.q);
    if (opts.sort) p.set("sort", opts.sort);
    if (opts.desc) p.set("desc", "true");
    const qs = p.toString();
    const path = `/api/v1/projects/${pid}/recordings${qs ? "?" + qs : ""}`;
    return authJSON<ListRecordingsResponse>(path);
}

export async function getRecording(pid: string, id: string): Promise<TerminalRecording> {
    return authJSON<TerminalRecording>(`/api/v1/projects/${pid}/recordings/${id}`);
}

// asciinema-player's fetch loader can't carry a Bearer header, so we
// pull the .cast bytes via authFetch and hand the player a blob URL.
// withInput: also what was typed, which takes recordings:read-input.
export async function fetchRecordingCastBlob(pid: string, id: string, withInput = false): Promise<Blob> {
    const read = async (cache?: RequestCache) =>
        (await authFetch(`/api/v1/projects/${pid}/recordings/${id}/${withInput ? "cast_with_input" : "cast"}`, { cache })).blob();
    const cast = await read();
    // No cast is empty, but v2.11 answers so for a packed one, and the browser
    // would keep that for a day.
    return cast.size > 0 ? cast : read("reload");
}

/** A part of the pictures of a desktop, by a Range header, and the size of all. */
export async function fetchDesktopPart(pid: string, id: string, range: string): Promise<{ bytes: Uint8Array; size: number }> {
    const r = await authFetch(`/api/v1/projects/${pid}/recordings/${id}/desktop`, { headers: { Range: `bytes=${range}` } });
    const bytes = new Uint8Array(await r.arrayBuffer());
    return { bytes, size: Number(r.headers.get("Content-Range")?.split("/")[1] ?? bytes.length) };
}

/** The input of a desktop, or only its pointer without recordings:read-input. */
export async function fetchDesktopInput(pid: string, id: string, withKeys: boolean): Promise<string> {
    const r = await authFetch(`/api/v1/projects/${pid}/recordings/${id}/${withKeys ? "desktop_input" : "desktop_pointer"}`);
    return r.text();
}

// A presigned object-store URL for downloading the cast with what was typed
// straight from the bucket, or null when the server streams downloads itself
// (--objects-presign-ttl off, or a local object store).
export async function getRecordingDownloadURL(pid: string, id: string): Promise<string | null> {
    try {
        const r = await authJSON<{ url: string }>(`/api/v1/projects/${pid}/recordings/${id}/download_url`);
        return r.url || null;
    } catch (e) {
        if (statusOf(e) === 404) return null;
        throw e;
    }
}

export async function updateRecording(
    pid: string,
    id: string,
    patch: { title?: string },
): Promise<TerminalRecording> {
    return authJSON<TerminalRecording>(`/api/v1/projects/${pid}/recordings/${id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(patch),
    });
}

export async function deleteRecording(pid: string, id: string): Promise<void> {
    await authFetch(`/api/v1/projects/${pid}/recordings/${id}`, { method: "DELETE" });
}
