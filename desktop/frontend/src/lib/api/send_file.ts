import { authJSON } from "../auth";
import { type BulkTask, postJSON } from "./bulk";
import type * as api from "./schema.gen";

// One file to many hosts (#651). Mirrors internal/api/handler_send_file_v1.go:
// the server keeps the file, encrypted, and a bulk task sends it.

export type FileChange = api.FileChange;

/** Server-side bound of one file. */
export const MAX_SENT_FILE = 64 << 20;

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}/files`;

/** Gives the file to the server, then sends it to hosts. */
export async function sendFileToHosts(pid: string, file: File, body: Omit<api.FileSend, "file_id" | "name">): Promise<BulkTask> {
    const held = await authJSON<api.HeldFile>(`${base(pid)}/held`, {
        method: "POST",
        headers: { "Content-Type": "application/octet-stream" },
        body: file,
    });
    return postJSON(`${base(pid)}/send`, { ...body, file_id: held.id, name: file.name });
}
