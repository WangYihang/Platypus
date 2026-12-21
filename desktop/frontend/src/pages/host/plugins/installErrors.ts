// Plain-language explanations of why an install failed (#509): the
// server's refusals (409 when the agent cannot run the build, or when
// the server does not trust the key that signed it, #475) and the
// agent's own error codes (bad signature, a publisher key that
// conflicts with the one the agent pinned for its key id).

import { humanizeError } from "@/lib/humanizeError";
import type { BulkInstallRow, InstallResult, ScopeChange } from "@/lib/api/agents/plugins";

const AGENT_HINTS: Record<string, string> = {
    signature_mismatch:
        "The signature does not match the wasm: the file changed after it was signed, or it was signed with a key other than the public key you picked.",
    signature_decode_failed: "The signature file is not a minisign signature.",
    publisher_key_conflict:
        "This agent already trusts a different public key under the same key id. Sign with that key, or generate a new key (a new key id) with platypus-cli plugin keygen.",
    publisher_key_invalid: "The public key file is not a minisign public key.",
    manifest_invalid: "The agent rejected plugin.yaml.",
    manifest_id_mismatch: "plugin.yaml names a different plugin id.",
    manifest_version_mismatch: "plugin.yaml names a different version.",
    capability_overgrant: "A granted capability is not requested by the manifest.",
    needs_agent_upgrade: "The agent is too old for this plugin. Upgrade the agent, then install again.",
};

/** The explanation for the agent error that ended a failed install,
 *  or null when there is none. */
export function installFailureHint(result: InstallResult): string | null {
    const failed = [...result.progress].reverse().find((p) => p.error_code);
    if (!failed?.error_code) return null;
    return AGENT_HINTS[failed.error_code] ?? null;
}

interface Refusal {
    status: number;
    error?: string;
    code?: string;
    missing?: string[];
    key_id?: string;
    scope_change?: ScopeChange;
}

function parseRefusal(err: unknown): Refusal | null {
    if (!(err instanceof Error)) return null;
    const m = err.message.match(/^(\d{3}):\s*(.*)$/s);
    if (!m) return null;
    try {
        return { status: Number(m[1]), ...(JSON.parse(m[2] ?? "") as object) };
    } catch {
        return { status: Number(m[1]) };
    }
}

/** The scope change an install or upgrade was refused for (409
 *  scope_change_needs_approval, #475), or null for any other error.
 *  The dialogs show it for approval and send its digest back. */
export function scopeChangeOf(err: unknown): ScopeChange | null {
    const r = parseRefusal(err);
    if (r?.status !== 409 || r.code !== "scope_change_needs_approval") return null;
    return r.scope_change ?? null;
}

/** Why the server refused the install, in words an operator can act
 *  on. Falls back to humanizeError. */
export function explainInstallError(err: unknown): string {
    const r = parseRefusal(err);
    if (r?.status === 409 && r.code === "scope_change_needs_approval") {
        return explainScopeChange(r.scope_change);
    }
    if (r?.status === 409 && r.code) {
        const why = explainPublisher(r.code, r.key_id) ?? explainIncompatible(r.code, r.missing);
        if (why) return why;
    }
    if (r?.status === 400 && r.error) return `The server rejected the files: ${r.error}`;
    return humanizeError(err);
}

/** Why the server refused the key that signed the build (#475). */
export function explainPublisher(code: string, keyID = ""): string | null {
    if (code === "publisher_not_trusted") {
        return `The server does not trust the publisher key ${keyID} that signed this plugin. Ask a server admin to trust key ${keyID} under Plugin publishers, then install again.`;
    }
    if (code === "publisher_key_conflict") {
        return `The server already knows key id ${keyID} with a different public key. Sign with that key, or generate a new key (a new key id) with platypus-cli plugin keygen.`;
    }
    return null;
}

/** Why an install over an installed plugin needs approval (#475):
 *  what it would add to what the plugin may do. */
export function explainScopeChange(ch?: ScopeChange): string {
    const head = ch?.from_version
        ? `The agent runs ${ch.plugin_id} ${ch.from_version}; installing ${ch.to_version} over it`
        : "This plugin is already installed; installing over it";
    if (!ch) return `${head} changes what it may do and needs approval. Use Change version on the host's Plugins tab to review it.`;
    const what: string[] = [];
    if (!ch.known) what.push("an unknown change (the agent does not report the installed scope)");
    if (ch.publisher_changed) what.push(`a different publisher key (${ch.from_key_id} to ${ch.to_key_id})`);
    if (ch.added_families?.length) what.push(`new capabilities: ${ch.added_families.join(", ")}`);
    for (const [family, entries] of Object.entries(ch.widened ?? {})) {
        what.push(`wider ${family}: ${entries.join(", ")}`);
    }
    return `${head} brings ${what.join("; ") || "a wider scope"}. Review the change and approve it to go ahead.`;
}

/** Why an agent cannot run a build, by the server's reason code. */
function explainIncompatible(code: string, missing: string[] = []): string | null {
    const what = missing.join(", ");
    if (code === "needs_agent_upgrade") {
        return `This agent is too old for the plugin (missing ${what}). Upgrade the agent, then install again.`;
    }
    if (code === "unsupported_plugin") {
        return `No agent can run this plugin: it imports ${what}, which Platypus does not provide.`;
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
            return "The agent is not connected. Install again once it is back.";
        case "in_progress":
            return "The agent stopped reporting before the install finished. Check the host's plugin list.";
        case "incompatible":
            return explainIncompatible(row.code ?? "", row.missing) ?? row.error ?? "The agent cannot run this plugin.";
        case "needs_approval":
            return explainScopeChange(row.scope_change);
        case "up_to_date":
            return "The agent already runs this version.";
    }
    const hint = row.code ? AGENT_HINTS[row.code] : undefined;
    return hint ?? (row.error ? `Install failed: ${row.error}` : "Install failed.");
}
