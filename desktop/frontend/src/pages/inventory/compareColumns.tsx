import type { ServerColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";
import type { ComparedCell, ComparedHost, ComparedRow, Comparison, CompareStatus } from "@/lib/api";
import { nameOf } from "@/lib/nouns";
import HiddenValue from "@/pages/host/plugins/shared/HiddenValue";

import type { CompareSection } from "./compareSections";
import { type T, translated, useT } from "@/i18n";

const STATUSES: Record<CompareStatus, Tone> = {
    different: "warning",
    missing: "info",
    hidden: "neutral",
    unknown: "neutral",
    same: "neutral",
};

interface Options {
    section: CompareSection;
    hosts: readonly ComparedHost[];
    counts?: Comparison["counts"];
    /** A stacked row has no header to name the host. */
    phone: boolean;
}

/** compareColumns are the item, its status and one column per host. */
export function compareColumns(t: T, { section, hosts, counts, phone }: Options): ServerColumn<ComparedRow>[] {
    const noun = nameOf(t, section.noun, 1);
    return [
        {
            id: "name",
            header: noun.charAt(0).toUpperCase() + noun.slice(1),
            primary: true,
            className: "md:max-w-72 md:whitespace-normal md:wrap-anywhere",
            cell: (r) => (section.prose ? translated("inventory:compare.fact", r.name, r.name) : <Mono>{r.name}</Mono>),
        },
        ...(section.group
            ? [
                  {
                      id: "group",
                      header: t(section.group),
                      phone: "left" as const,
                      className: "text-text-secondary md:max-w-60 md:whitespace-normal md:wrap-anywhere",
                      cell: (r: ComparedRow) => r.group || "—",
                  },
              ]
            : []),
        {
            id: "status",
            header: t("common:status.label"),
            phone: "beside",
            filter: {
                options: (Object.keys(STATUSES) as CompareStatus[]).map((value) => ({
                    value,
                    label: t(`inventory:compare.status.${value}`),
                    count: counts?.[value],
                })),
            },
            cell: (r) => (
                <Badge tone={STATUSES[r.status]} title={t(`inventory:compare.why.${r.status}`)}>
                    {t(`inventory:compare.status.${r.status}`)}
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
    const t = useT();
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
            {more > 0 && <span className="shrink-0 text-xs text-text-muted">{t("inventory:compare.moreValues", { n: more })}</span>}
            {!!cell.count && <span className="shrink-0 text-xs text-text-muted">{t("inventory:compare.processes", { count: cell.count })}</span>}
        </span>
    );
}

export function Absent({ cell, host }: { cell: ComparedCell; host: ComparedHost }) {
    const t = useT();
    const text = t(cell.state === "absent" ? "inventory:compare.status.missing" : host.collected ? "inventory:compare.notKnown" : "inventory:compare.noData");
    return <span className={cell.state === "absent" ? "text-text-secondary" : "text-text-muted"}>{text}</span>;
}

export function Value({ value }: { value: string }) {
    const t = useT();
    if (value === "") return <span className="text-text-muted">{t("inventory:compare.empty")}</span>;
    return (
        <span className="text-xs">
            <HiddenValue value={value} why={t("inventory:compare.valueHidden")} />
        </span>
    );
}
