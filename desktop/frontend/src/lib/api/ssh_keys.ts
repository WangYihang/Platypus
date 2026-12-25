import { type BulkTask, postJSON } from "./bulk";
import type * as api from "./schema.gen";

// SSH keys on many hosts (#650). Mirrors internal/api/handler_ssh_keys_v1.go:
// all answer with a bulk task.

export type SSHKeyChanges = api.SSHKeyChanges;

export type SSHKeyFile = api.SSHKeyFile;

/** Server-side bound of one task. */
export const MAX_SSH_KEYS = 20;

const base = (pid: string) => `/api/v1/projects/${encodeURIComponent(pid)}/ssh_keys`;

/** Lets keys sign in as one user. */
export function addSSHKeys(pid: string, body: api.SSHKeysAdd): Promise<BulkTask> {
    return postJSON(`${base(pid)}/add`, body);
}

/** Removes keys from every account of hosts. */
export function removeSSHKeys(pid: string, body: api.SSHKeysRemove): Promise<BulkTask> {
    return postJSON(`${base(pid)}/remove`, body);
}

/** Puts back the files that a task replaced. */
export function restoreSSHKeys(pid: string, taskID: string): Promise<BulkTask> {
    return postJSON(`/api/v1/projects/${encodeURIComponent(pid)}/bulk_tasks/${encodeURIComponent(taskID)}/restore`, {});
}
