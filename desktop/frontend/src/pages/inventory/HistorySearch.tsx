import type { ServerColumn } from "@/components/DataTable";
import DayField from "@/components/DayField";
import Mono from "@/components/Mono";
import {
    type HistoryMatch,
    type HistorySearchOpts,
    type HistorySearchPage,
    historySearchParams,
    searchProjectCommandHistory,
} from "@/lib/api";
import { dayToUnix } from "@/lib/time";

import SearchPanel, { HostField, SearchField } from "./SearchPanel";
import { locale, type T, t, useT } from "@/i18n";

const PAGE_ROWS = 200;
const MAX_DISPLAYED_COMMAND = 2000;

const BLANK = { q: "", user: "", shell: "", since: "", until: "", hosts: [] as readonly string[] };
type Draft = typeof BLANK;

const toOpts = (d: Draft): HistorySearchOpts => ({
    q: d.q,
    user: d.user.trim(),
    shell: d.shell.trim(),
    since: dayToUnix(d.since, false),
    until: dayToUnix(d.until, true),
    hosts: d.hosts,
    limit: PAGE_ROWS,
});

const secondary = "text-text-secondary";

const columns = (t: T): ServerColumn<HistoryMatch>[] => [
    {
        id: "command",
        header: t("inventory:column.command"),
        phone: "below",
        className: "min-w-80 whitespace-normal wrap-anywhere",
        cell: (e) => (
            <Mono>
                {e.command.length > MAX_DISPLAYED_COMMAND ? `${e.command.slice(0, MAX_DISPLAYED_COMMAND)}…` : e.command}
            </Mono>
        ),
    },
    { id: "user", header: t("inventory:column.user"), phone: "right", className: secondary, cell: (e) => e.username },
    {
        id: "time",
        header: t("inventory:column.time"),
        phone: "left",
        className: secondary,
        cell: (e) => {
            const at = e.occurred_at_unix || e.first_seen_at_unix;
            return at ? new Date(at * 1000).toLocaleString(locale()) : "—";
        },
    },
    { id: "source", header: t("inventory:column.source"), className: secondary, cell: (e) => <Mono>{e.source_path}</Mono> },
];

const withheld = (pages: readonly HistorySearchPage[]) => pages.reduce((n, p) => n + (p.withheld ?? 0), 0);

// The server counts the matches on archived hosts as it reaches them, so
// the total shrinks by those of each page loaded.
const total = ([first, ...rest]: readonly HistorySearchPage[]) => (first?.total ?? 0) - withheld(rest);

function note(pages: readonly HistorySearchPage[]) {
    const n = withheld(pages);
    return n > 0 && t("inventory:search.commandsHidden", { count: n });
}

// HistorySearch finds commands in the recorded shell histories.
export default function HistorySearch() {
    const t = useT();
    return (
        <SearchPanel
            id="history-matches"
            noun="command"
            kind="command_history"
            view="history"
            blank={BLANK}
            fields={(d, change, choose) => (
                <>
                    <SearchField label={t("inventory:search.command")} className="w-60" value={d.q} onChange={(q) => change({ q })} />
                    <SearchField label={t("inventory:column.user")} className="w-28" value={d.user} onChange={(user) => change({ user })} />
                    <SearchField label={t("inventory:search.shell")} className="w-24" value={d.shell} onChange={(shell) => change({ shell })} />
                    <DayField label={t("inventory:search.since")} value={d.since} onChange={(since) => change({ since })} />
                    <DayField label={t("inventory:search.until")} value={d.until} onChange={(until) => change({ until })} />
                    <HostField value={d.hosts} onChange={(hosts) => choose({ hosts })} />
                </>
            )}
            search={(projectID, d, cursor) => searchProjectCommandHistory(projectID, toOpts(d), cursor)}
            columns={columns}
            rowID={(e) => String(e.id)}
            total={total}
            note={note}
            export={{ kind: "command-history", params: (d) => historySearchParams(toOpts(d)) }}
        />
    );
}
