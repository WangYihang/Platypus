import type { BulkTask, BulkTaskHost, BulkTaskKind, SSHKeyFile } from "@/lib/api";
import { t, word } from "@/i18n";

// What a task that changes SSH keys says of itself and its hosts (#650).

export const isKeyKind = (kind: BulkTaskKind) => kind === "ssh_key_add" || kind === "ssh_key_remove" || kind === "ssh_key_restore";

const filesIn = (h: BulkTaskHost, state: SSHKeyFile["state"]) => (h.ssh_keys?.files ?? []).filter((f) => f.state === state);

/** The files of a host that have a copy to go back to. */
export const restorable = (h: BulkTaskHost) => (h.ssh_keys?.files ?? []).filter((f) => f.copy);

export const canRestore = (task: BulkTask) =>
    (task.kind === "ssh_key_add" || task.kind === "ssh_key_remove") &&
    task.state === "finished" &&
    !!((task.counts.succeeded ?? 0) + (task.counts.failed ?? 0));

/** The keys by comment, or by fingerprint where there is none. */
export const keyNames = ({ request: r }: BulkTask) => r?.fingerprints?.map((fp, i) => r.names?.[i] || fp).join(", ");

/** What became of a host, in a sentence. */
export function keySentence(kind: BulkTaskKind, h: BulkTaskHost): string {
    const failure = h.state === "failed" && ((h.code && word("tasks:keys.code", h.code, "")) || h.error);
    const changed = filesIn(h, "changed").length;
    const parts = [
        failure,
        changed > 0 && t(`tasks:keys.changed.${kind as "ssh_key_add"}`, { count: changed }),
        !failure && changed === 0 && t(`tasks:keys.nothing.${kind as "ssh_key_add"}`),
        !!h.ssh_keys?.last_key?.length && t("tasks:keys.lastKey", { users: h.ssh_keys.last_key.join(", ") }),
        !!h.ssh_keys?.unseen?.length && t("tasks:keys.unseenShort"),
    ];
    return parts.filter(Boolean).join(" · ");
}
