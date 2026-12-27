import type { BulkTaskHost, BulkTaskKind } from "@/lib/api";
import { t } from "@/i18n";

// What a task that deletes files, or moves them to the trash, says of its host.

export const isRemovalKind = (kind: BulkTaskKind) => kind === "file_delete" || kind === "file_trash";

/** How far it got, in a sentence; "" before it has begun. */
export function removedSentence(kind: BulkTaskKind, { removed, state }: BulkTaskHost): string {
    if (!removed) return "";
    const { done, left, total } = removed;
    if (state === "running") return t("tasks:removed.progress", { done: done + left, total });
    return t(kind === "file_trash" ? "tasks:removed.trashed" : "tasks:removed.deleted", { done, total });
}
