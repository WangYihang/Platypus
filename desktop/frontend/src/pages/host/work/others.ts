import type { T } from "@/i18n";
import type { HostWorkItem } from "@/lib/api";
import { personName } from "@/lib/personName";
import { formatSeconds } from "@/lib/time";

const SHOWN = 5;

const what = (t: T, w: HostWorkItem) => (w.task_kind ? t(`tasks:kind.${w.task_kind}`) : t(`work:kind.${w.kind}`));

// Nobody needs the seconds of 42 minutes.
function lasted(w: HostWorkItem): string {
    const seconds = Math.max(0, (Date.now() - w.started_at_ms) / 1000);
    return formatSeconds(seconds < 60 ? seconds : seconds - (seconds % 60));
}

/** "terminal, 42m; tunnel, 3m": each kind once, the longest first. */
export function workList(t: T, work: readonly HostWorkItem[]): string {
    const longest = new Map<string, HostWorkItem>();
    for (const w of work) if (!longest.has(what(t, w))) longest.set(what(t, w), w);
    return [...longest].map(([kind, w]) => t("work:since", { what: kind, time: lasted(w) })).join(t("work:semicolon"));
}

/** What the others do on these hosts, as a question says it; undefined when
 *  they do nothing. */
export function othersAt(t: T, work: readonly HostWorkItem[], hostIDs: readonly string[]) {
    const here = work.filter((w) => !w.mine && hostIDs.includes(w.host_id));
    if (!here.length) return undefined;
    // A schedule is nobody.
    const byPerson = Map.groupBy(here, (w) => (w.automatic ? "" : w.user_id));
    const people = byPerson.size - (byPerson.has("") ? 1 : 0);
    const hosts = new Set(here.map((w) => w.host_id)).size;
    const lines = [...byPerson].slice(0, SHOWN).map(([id, theirs]) => {
        const who = id ? personName(t, theirs[0]!.username) : t("work:automatic");
        return t("work:person", { who, work: workList(t, theirs) });
    });
    const more = byPerson.size - lines.length;
    const one = hostIDs.length === 1;
    return {
        title: people === 0
            ? t(one ? "work:others.automatic" : "work:others.automaticOnHosts", { count: hosts })
            : t(one ? "work:others.people" : hosts === 1 ? "work:others.peopleOnOne" : "work:others.peopleOnHosts", { count: people, hosts }),
        lines: more > 0 ? [...lines, t("work:others.more", { count: more })] : lines,
    };
}
