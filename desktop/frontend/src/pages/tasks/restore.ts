import type { BulkTask, BulkTaskHost, BulkTaskKind } from "@/lib/api";
import { t } from "@/i18n";

import { isFileKind } from "./sentFile";

// Going back to what a task replaced: files with SSH keys (#650), a sent
// file (#651).

const KEEP_COPIES: readonly BulkTaskKind[] = ["ssh_key_add", "ssh_key_remove", "file_send"];

/** Whether a host has a copy to go back to. */
export const hasCopy = (h: BulkTaskHost) => !!h.file?.copy || !!h.ssh_keys?.files?.some((f) => f.copy);

export const canRestore = (task: BulkTask) =>
    KEEP_COPIES.includes(task.kind) && task.state === "finished" && !!((task.counts.succeeded ?? 0) + (task.counts.failed ?? 0) + (task.counts.unknown ?? 0));

export const restoreLabel = (kind: BulkTaskKind) => t(isFileKind(kind) ? "tasks:file.restore.open" : "tasks:keys.restore.open");
