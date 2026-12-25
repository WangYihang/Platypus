import type { BulkTask, BulkTaskHost, BulkTaskKind } from "@/lib/api";
import { t, word } from "@/i18n";

// What a task that sends a file, or puts the old one back, says of itself and
// its hosts (#651).

export const isFileKind = (kind: BulkTaskKind) => kind === "file_send" || kind === "file_restore";

/** The title of the task: the name of the file and its path on the hosts. */
export function fileTitle(kind: "file_send" | "file_restore", title: string): string {
    const at = title.indexOf(" → /");
    return at < 0 ? title : t(`tasks:title.${kind}`, { name: title.slice(0, at), path: title.slice(at + 3) });
}

/** Whether the server has deleted the file, so that nobody can send it again. */
export const fileGone = (task: BulkTask) => !!task.file_until_ms && task.file_until_ms < Date.now();

/** A copy as seen from the folder of the file. */
const beside = (copy: string) => copy.split("/").slice(-2).join("/");

/** What became of a host, in a sentence. */
export function fileSentence(h: BulkTaskHost): string {
    const failure = h.state === "failed" && ((h.code && word("tasks:file.code", h.code, "")) || h.error);
    const { state, copy } = h.file ?? {};
    return [failure, !failure && state && t(`tasks:file.state.${state}`), copy && t("tasks:file.oldFile", { path: beside(copy) })]
        .filter(Boolean)
        .join(" · ");
}
