import type { Host } from "@/lib/api";

// Pure helpers for bulk actions on many hosts (#502).
// A bulk action goes to the agent ids previewed when its dialog
// opened; the tag filters only describe that choice (the selector the
// server records in the activity log).

/** The agent ids of hosts, in order: hosts without an agent are dropped, repeats kept once. */
export function targetsFromHosts(hosts: readonly Host[]): string[] {
    const seen = new Set<string>();
    const out: string[] = [];
    for (const h of hosts) {
        const id = h.agent_id;
        if (!id || seen.has(id)) continue;
        seen.add(id);
        out.push(id);
    }
    return out;
}

/** The selector for the active tag filters: "tag:env=prod,tag:role=db". */
export function selectorLabel(tags: readonly string[]): string {
    return tags.map((t) => `tag:${t}`).join(",");
}

/**
 * Splits a command line into the exec request's command and args: as
 * `sh -c <line>` with a shell, else on whitespace (no quoting).
 */
export function commandFromLine(line: string, shell: boolean): { command: string; args: string[] } {
    const trimmed = line.trim();
    if (shell) return { command: "sh", args: ["-c", trimmed] };
    const [command = "", ...args] = trimmed.split(/\s+/).filter(Boolean);
    return { command, args };
}
