import DataList from "@/components/DataList";
import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { ComparedCell, ComparedHost, ComparedRow, Comparison, CompareStatus } from "@/lib/api";
import HiddenValue from "@/pages/host/plugins/shared/HiddenValue";

import type { CompareSection } from "./compareSections";

const STATUSES: Record<CompareStatus, { label: string; tone: Tone; why: string }> = {
    different: { label: "Different", tone: "warning", why: "The values differ" },
    missing: { label: "Missing", tone: "info", why: "At least one host does not have it" },
    hidden: { label: "Not compared", tone: "neutral", why: "A value is hidden, so nothing is said about it" },
    unknown: { label: "Unknown", tone: "neutral", why: "There is not enough data to compare it" },
    same: { label: "Same", tone: "neutral", why: "The same on every host with data" },
};

const HIDDEN = "Hidden by the inventory policy, or because your role lacks inventory:secrets";

interface Options {
    section: CompareSection;
    hosts: readonly ComparedHost[];
    counts?: Comparison["counts"];
    /** A stacked row has no header to name the host. */
    phone: boolean;
}

/** compareColumns are the item, its status and one column per host. */
export function compareColumns({ section, hosts, counts, phone }: Options): ServerColumn<ComparedRow>[] {
    return [
        {
            id: "name",
            header: section.noun[0].toUpperCase() + section.noun.slice(1),
            primary: true,
            className: "md:max-w-72 md:whitespace-normal md:wrap-anywhere",
            cell: (r) => (section.prose ? r.name : <Mono>{r.name}</Mono>),
        },
        ...(section.group
            ? [
                  {
                      id: "group",
                      header: section.group,
                      phone: "left" as const,
                      className: "text-text-secondary md:max-w-60 md:whitespace-normal md:wrap-anywhere",
                      cell: (r: ComparedRow) => r.group || "—",
                  },
              ]
            : []),
        {
            id: "status",
            header: "Status",
            phone: "beside",
            filter: {
                options: Object.entries(STATUSES).map(([value, { label }]) => ({
                    value,
                    label,
                    count: counts?.[value as CompareStatus],
                })),
            },
            cell: (r) => (
                <Badge tone={STATUSES[r.status].tone} title={STATUSES[r.status].why}>
                    {STATUSES[r.status].label}
                </Badge>
            ),
        },
        ...hosts.map(
            (h, i): ServerColumn<ComparedRow> => ({
                id: h.host_id,
                header: h.hostname,
                phone: "below",
                cell: (r) => (
                    <span className="flex min-w-0 items-baseline gap-2">
                        {phone && <span className="w-24 shrink-0 truncate text-text-secondary">{h.hostname}</span>}
                        <Cell cell={r.cells[i]} host={h} />
                    </span>
                ),
            }),
        ),
    ];
}

// Cell is what one host has, in one line; the rest is in the detail.
function Cell({ cell, host }: { cell: ComparedCell | undefined; host: ComparedHost }) {
    // The rows of other hosts, until those of these are here.
    if (!cell) return null;
    if (cell.state !== "present") return <Absent cell={cell} host={host} />;
    const [value = "", ...others] = cell.values ?? [];
    const more = others.length + (cell.values_omitted ?? 0);
    return (
        <span className="flex min-w-0 items-baseline gap-2">
            <span className="min-w-0 truncate md:max-w-60">
                <Value value={value} />
            </span>
            {more > 0 && <span className="shrink-0 text-xs text-text-muted">+{more} more</span>}
        </span>
    );
}

function Absent({ cell, host }: { cell: ComparedCell; host: ComparedHost }) {
    const text = cell.state === "absent" ? "Missing" : host.collected ? "Not known" : "No data";
    return <span className={cell.state === "absent" ? "text-text-secondary" : "text-text-muted"}>{text}</span>;
}

function Value({ value }: { value: string }) {
    if (value === "") return <span className="text-text-muted">empty</span>;
    return (
        <span className="text-xs">
            <HiddenValue value={value} why={HIDDEN} />
        </span>
    );
}

/** CellDetail has all of a row's values, and says where they are cut. */
export function CellDetail({ row, hosts }: { row: ComparedRow; hosts: readonly ComparedHost[] }) {
    return (
        <div className="grid gap-2">
            <p className="text-sm text-text-secondary">{STATUSES[row.status].why}.</p>
            <DataList
                items={hosts.map((h, i) => ({ label: h.hostname, value: <Whole cell={row.cells[i]} host={h} /> }))}
            />
        </div>
    );
}

function Whole({ cell, host }: { cell: ComparedCell | undefined; host: ComparedHost }) {
    if (!cell) return null;
    if (cell.state !== "present") return <Absent cell={cell} host={host} />;
    const notes = [
        cell.count && cell.count > 1 && `${cell.count} processes`,
        cell.values_omitted && `${cell.values_omitted} more values are not shown; the export has them`,
        cell.value_truncated && "cut here; the export has the whole value",
        cell.incomplete && "the collection may have missed some of it",
    ].filter(Boolean);
    return (
        <div className="grid gap-1 whitespace-pre-wrap">
            {(cell.values ?? []).map((v) => (
                <div key={v}>
                    <Value value={v} />
                </div>
            ))}
            {notes.length > 0 && <div className="text-xs text-text-muted">{notes.join("; ")}</div>}
        </div>
    );
}
