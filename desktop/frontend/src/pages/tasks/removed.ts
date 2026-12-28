import type { BulkTask, BulkTaskHost, BulkTaskKind } from "@/lib/api";
import { parentPath } from "@/pages/host/files/paths";
import { t, word } from "@/i18n";

// What a task that deletes files, or moves them to the trash, says of its host.

export const isRemovalKind = (kind: BulkTaskKind) => kind === "file_delete" || kind === "file_trash";

/** The view of the host that has the folder of a removal: what is left is chosen there. */
export function folderView({ kind, request }: BulkTask): string | undefined {
    const [first] = request?.paths ?? [];
    return isRemovalKind(kind) && first ? `files?file=${encodeURIComponent(`${parentPath(first)}/`)}` : undefined;
}

/** The server says of many "100 in /srv/uploads/". */
export function removalTitle(kind: "file_delete" | "file_trash", title: string): string {
    const [, n, folder] = /^(\d+) in (.*)$/s.exec(title) ?? [];
    return n ? t(`tasks:title.some_${kind}`, { n, path: `${folder}…` }) : t(`tasks:title.${kind}`, { path: title });
}

/** How many a removal has not taken away: only those are tried again. */
export const remaining = ({ kind }: BulkTask, hosts: readonly BulkTaskHost[] | null) => {
    const did = isRemovalKind(kind) ? hosts?.[0]?.removed : undefined;
    return did && did.total - did.done;
};

/** How far it got, in a sentence; "" before it has begun. */
export function removedSentence(kind: BulkTaskKind, { removed, state, code = "", error = "" }: BulkTaskHost): string {
    if (!removed) return "";
    const { done, left, total } = removed;
    if (state === "running") return t("tasks:removed.progress", { done: done + left, total });
    const gone = t(kind === "file_trash" ? "tasks:removed.trashed" : "tasks:removed.deleted", { done, total });
    if (state === "unknown") return t("tasks:removed.atLeast", { done, total });
    // It stopped between two of them.
    return state === "cancelled" || code === "connection_lost" ? t("tasks:removed.stopped", { gone, why: word("tasks:removed.why", code, error) }) : gone;
}
