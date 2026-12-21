import { authJSON } from "../auth";
import type { HostTag } from "./hosts";

// Host notes and tags (#487, UI #501). Reading needs hosts:read,
// editing hosts:annotate; the server enforces both and validates the
// note length and tag keys/values. Notes and tags are user content:
// render them as plain text.

export interface HostNote {
    note: string;
    updated_by?: string;
    updated_at_unix?: number;
}

export interface HostAnnotations {
    note: HostNote;
    tags: HostTag[];
    // Whether the caller holds hosts:annotate on this host.
    can_edit: boolean;
}

// Server limits, mirrored only as hints for the form; the server's
// answer is what counts.
export const HOST_NOTE_MAX_BYTES = 16384;
export const HOST_TAG_KEY_MAX = 64;
export const HOST_TAG_VALUE_MAX = 256;

function hostPath(pid: string, hid: string): string {
    return `/api/v1/projects/${encodeURIComponent(pid)}/hosts/${encodeURIComponent(hid)}`;
}

export async function getHostAnnotations(pid: string, hid: string): Promise<HostAnnotations> {
    const a = await authJSON<HostAnnotations>(`${hostPath(pid, hid)}/annotations`);
    return { ...a, tags: a.tags ?? [] };
}

export async function setHostNote(pid: string, hid: string, note: string): Promise<HostNote> {
    return authJSON<HostNote>(`${hostPath(pid, hid)}/note`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ note }),
    });
}

export async function setHostTag(
    pid: string,
    hid: string,
    key: string,
    value: string,
): Promise<HostTag> {
    return authJSON<HostTag>(`${hostPath(pid, hid)}/tags`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(value ? { key, value } : { key }),
    });
}

export async function deleteHostTag(pid: string, hid: string, key: string): Promise<void> {
    await authJSON<{ removed: boolean }>(
        `${hostPath(pid, hid)}/tags?key=${encodeURIComponent(key)}`,
        { method: "DELETE" },
    );
}
