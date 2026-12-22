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

const COLUMNS: ServerColumn<HistoryMatch>[] = [
    {
        id: "command",
        header: "Command",
        phone: "below",
        className: "min-w-80 whitespace-normal wrap-anywhere",
        cell: (e) => (
            <Mono>
                {e.command.length > MAX_DISPLAYED_COMMAND ? `${e.command.slice(0, MAX_DISPLAYED_COMMAND)}…` : e.command}
            </Mono>
        ),
    },
    { id: "user", header: "User", phone: "right", className: secondary, cell: (e) => e.username },
    {
        id: "time",
        header: "Time",
        phone: "left",
        className: secondary,
        cell: (e) => {
            const at = e.occurred_at_unix || e.first_seen_at_unix;
            return at ? new Date(at * 1000).toLocaleString() : "—";
        },
    },
    { id: "source", header: "Source", className: secondary, cell: (e) => <Mono>{e.source_path}</Mono> },
];

const withheld = (pages: readonly HistorySearchPage[]) => pages.reduce((n, p) => n + (p.withheld ?? 0), 0);

// The server counts the matches of masked text as it reaches them, so the
// total shrinks by those of each page loaded.
const total = (pages: readonly HistorySearchPage[]) => pages[0].total + (pages[0].withheld ?? 0) - withheld(pages);

function note(pages: readonly HistorySearchPage[]) {
    const n = withheld(pages);
    return n > 0 && `${n} more ${n === 1 ? "command is" : "commands are"} hidden: they matched only inside masked text.`;
}

// HistorySearch finds commands in the recorded shell histories.
export default function HistorySearch() {
    return (
        <SearchPanel
            id="history-matches"
            noun="command"
            view="history"
            blank={BLANK}
            fields={(d, change, choose) => (
                <>
                    <SearchField label="Command contains" className="w-60" value={d.q} onChange={(q) => change({ q })} />
                    <SearchField label="User" className="w-28" value={d.user} onChange={(user) => change({ user })} />
                    <SearchField label="Shell" className="w-24" value={d.shell} onChange={(shell) => change({ shell })} />
                    <DayField label="Since" value={d.since} onChange={(since) => change({ since })} />
                    <DayField label="Until" value={d.until} onChange={(until) => change({ until })} />
                    <HostField value={d.hosts} onChange={(hosts) => choose({ hosts })} />
                </>
            )}
            search={(projectID, d, cursor) => searchProjectCommandHistory(projectID, toOpts(d), cursor)}
            columns={COLUMNS}
            rowID={(e) => String(e.id)}
            total={total}
            note={note}
            export={{ kind: "command-history", params: (d) => historySearchParams(toOpts(d)) }}
        />
    );
}
