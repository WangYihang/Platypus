import dayjs from "dayjs";

import type { LogEntry, LogSearchHost } from "@/lib/api";
import type { Tone } from "@/layout/theme";
import { type TextKey, t } from "@/i18n";
import { lookOnlyRefusal } from "@/lib/lookOnly";

/** The longest time a host reads, as in log_search.go. */
const SECONDS = 30;

/** An entry with its host. */
export interface Row extends LogEntry {
    host: LogSearchHost;
}

/** The entries of all hosts in one list, the newest first and those without a
 *  time last. */
export function merged(found: Iterable<LogSearchHost>): Row[] {
    const at = (r: Row) => (r.time ? dayjs(r.time).valueOf() : -Infinity);
    return [...found]
        .flatMap((host) => host.entries.map((e): Row => ({ ...e, host })))
        .map((row) => [at(row), row] as const)
        // Not a difference: -Infinity minus itself is no number.
        .sort(([a], [b]) => (a === b ? 0 : a < b ? 1 : -1))
        .map(([, row]) => row);
}

/** What is copied: a line for each entry, with the time in UTC. */
export const asText = (rows: readonly Row[]) =>
    rows.map((r) => [r.time ?? "-", r.host.hostname, r.source, r.text].join("  ")).join("\n");

/** The text in pieces: every second one is what was searched for. */
export function split(text: string, wanted: string): string[] {
    return text.split(new RegExp(`(${wanted.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")})`, "gi"));
}

const FAILED: Record<string, TextKey> = {
    offline: "logSearch:failed.offline",
    unsupported: "logSearch:failed.unsupported",
    not_reached: "logSearch:failed.notReached",
    no_journal: "logSearch:failed.noJournal",
    no_file: "logSearch:failed.noFile",
    not_a_file: "logSearch:failed.notAFile",
    not_readable: "logSearch:failed.notReadable",
    no_container: "logSearch:failed.noContainer",
    no_tool: "logSearch:failed.noTool",
    plugin_not_installed: "logSearch:failed.noPlugin",
};

/** Why a host was not, or not fully, searched; "" when it was. */
export function trouble(h: LogSearchHost, name: string): string {
    const refused = lookOnlyRefusal(h.error);
    if (refused) return refused;
    if (h.state === "failed") {
        const known = FAILED[h.code ?? ""];
        return known ? t(known, { name }) : t("logSearch:failed.other", { error: h.error ?? h.code ?? "" });
    }
    const notes: string[] = [];
    if (h.stopped) {
        notes.push(
            h.stopped === "error"
                ? t("logSearch:stopped.error", { error: h.error ?? "" })
                : t(`logSearch:stopped.${h.stopped}`, { count: h.entries.length, seconds: SECONDS }),
        );
        if (h.until) notes.push(t("logSearch:stopped.until", { time: moment(h.until) }));
        else if (h.from) notes.push(t("logSearch:stopped.from", { time: moment(h.from) }));
    }
    if (h.own_only) notes.push(t("logSearch:stopped.ownOnly"));
    if (h.skipped) notes.push(t("logSearch:stopped.skipped"));
    return notes.join(t("logSearch:stopped.between"));
}

const moment = (time: string) => dayjs(time).format(t("logSearch:stopped.format"));

/** A host's state in the list of hosts. */
export function stateOf(h: LogSearchHost | undefined, running: boolean): { tone: Tone; label: string } {
    if (!h) return running ? { tone: "info", label: t("logSearch:state.running") } : { tone: "neutral", label: t("logSearch:state.stopped") };
    if (h.state === "failed") return h.code === "offline" ? { tone: "neutral", label: t("logSearch:state.offline") } : { tone: "danger", label: t("logSearch:state.failed") };
    if (h.state === "partial") return { tone: "warning", label: t("logSearch:state.partial") };
    return h.entries.length > 0 ? { tone: "success", label: t("logSearch:state.done") } : { tone: "neutral", label: t("logSearch:state.nothing") };
}
