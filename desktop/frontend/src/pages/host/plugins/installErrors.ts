// Plain-language explanations of why an install failed (#509): the
// server's refusals (409 when the agent cannot run the build, or when
// the server does not trust the key that signed it, #475) and the
// agent's own error codes (bad signature, a publisher key that
// conflicts with the one the agent pinned for its key id).

import { ApiError } from "@/lib/apiError";
import { humanizeError } from "@/lib/humanizeError";
import { lookOnlyRefusal } from "@/lib/lookOnly";
import { type BulkTask, taskOfOneEnded } from "@/lib/api/bulk";
import type { BulkInstallRow, ScopeChange } from "@/lib/api/agents/plugins";
import { pluginCommand } from "@/lib/pluginCommand";
import { t, word } from "@/i18n";

/** The explanation of an agent error code, or null when there is none. */
const agentHint = (code: string) => word("plugins:agentError", code, "") || null;

/** Waits until the task has installed the plugin on its host. Throws why not. */
export async function pluginInstalled(pid: string, { id }: BulkTask): Promise<void> {
    const host = await taskOfOneEnded(pid, id);
    if (host.state === "succeeded") return;
    throw new Error(host.plugin ? explainBulkInstallRow(host.plugin) : (host.error ?? t("plugins:bulk.lost")));
}

/** The scope change an install or upgrade was refused for (409
 *  scope_change_needs_approval, #475), or null for any other error.
 *  The dialogs show it for approval and send its digest back. */
export function scopeChangeOf(err: unknown): ScopeChange | null {
    if (!(err instanceof ApiError) || err.code !== "scope_change_needs_approval") return null;
    return err.body.scope_change ?? null;
}

/** The marketplace now gives other files than those that were reviewed. */
export function isBuildChanged(err: unknown): boolean {
    return err instanceof ApiError && err.code === "build_changed";
}

/** Why the server refused the install, in words an operator can act
 *  on. Falls back to humanizeError. */
export function explainInstallError(err: unknown): string {
    if (err instanceof ApiError) {
        const { code = "", error, key_id, missing, scope_change } = err.body;
        if (code === "build_changed") return t("plugins:refused.buildChanged");
        if (code === "manifest_not_signed") return t("plugins:agentError.manifest_not_signed");
        if (code === "scope_change_needs_approval") return explainScopeChange(scope_change);
        const why = explainPublisher(code, key_id) ?? explainIncompatible(code, missing);
        if (why) return why;
        if (err.status === 400 && error) return t("plugins:refused.files", { error });
    }
    return humanizeError(err);
}

/** Why the server refused the key that signed the build (#475). */
export function explainPublisher(code: string, keyID = ""): string | null {
    if (code === "publisher_not_trusted") {
        return t("plugins:refused.notTrusted", { key: keyID });
    }
    if (code === "publisher_key_conflict") {
        return t("plugins:refused.keyConflict", { key: keyID });
    }
    return null;
}

/** Why an install over an installed plugin needs approval (#475):
 *  what it would add to what the plugin may do. */
export function explainScopeChange(ch?: ScopeChange): string {
    if (!ch) return t("plugins:over.noChange");
    const parts: string[] = [];
    if (!ch.known) parts.push(t("plugins:over.unknown"));
    if (ch.publisher_changed) parts.push(t("plugins:over.publisher", { from: ch.from_key_id ?? "", to: ch.to_key_id }));
    if (ch.added_families?.length) parts.push(t("plugins:over.added", { families: ch.added_families.join(", ") }));
    for (const [family, entries] of Object.entries(ch.widened ?? {})) {
        parts.push(t("plugins:over.wider", { family, entries: entries.map(pluginCommand).join(", ") }));
    }
    const what = parts.join(t("plugins:over.separator")) || t("plugins:over.widerScope");
    return ch.from_version
        ? t("plugins:over.brings", { plugin: ch.plugin_id, from: ch.from_version, to: ch.to_version, what })
        : t("plugins:over.installedBrings", { what });
}

/** Why an agent cannot run a build, by the server's reason code. */
function explainIncompatible(code: string, missing: string[] = []): string | null {
    const what = missing.join(", ");
    if (code === "needs_agent_upgrade") {
        return t("plugins:refused.agentTooOld", { missing: what });
    }
    if (code === "unsupported_plugin") {
        return t("plugins:refused.unsupported", { imports: what });
    }
    return null;
}

/** Why one host of a bulk install (#508) did not end up with the
 *  plugin, in plain words; empty when it did. */
export function explainBulkInstallRow(row: BulkInstallRow): string {
    switch (row.status) {
        case "installed":
            return "";
        case "offline":
            return t("plugins:bulk.offline");
        case "in_progress":
            return t("plugins:bulk.lost");
        case "incompatible":
            return explainIncompatible(row.code ?? "", row.missing) ?? row.error ?? t("plugins:bulk.incompatible");
        case "needs_approval":
            return explainScopeChange(row.scope_change);
        case "up_to_date":
            return t("plugins:bulk.upToDate");
    }
    const refused = lookOnlyRefusal(`${row.code} ${row.error}`);
    if (refused) return refused;
    const hint = row.code ? agentHint(row.code) : null;
    return hint ?? (row.error ? t("plugins:bulk.failedWhy", { error: row.error }) : t("plugins:bulk.failed"));
}
