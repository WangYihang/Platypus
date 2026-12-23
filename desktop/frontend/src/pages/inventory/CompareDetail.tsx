import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type ComparedCell, type ComparedHost, type ComparedRow, getComparedRow } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import { Absent, Value } from "./compareColumns";
import { useT } from "@/i18n";

interface Props {
    row: ComparedRow;
    hosts: readonly ComparedHost[];
    section: string;
}

// CompareDetail has all of a row's values. Long ones are cut in the list
// and fetched whole when asked for.
export default function CompareDetail({ row, hosts, section }: Props) {
    const t = useT();
    const project = useCurrentProject();
    const [open, setOpen] = useState(false);
    const opts = { hosts: hosts.map((h) => h.host_id), section };
    const whole = useQuery({
        queryKey: qk.inventoryCompare(project.id, { ...opts, row: row.key }),
        queryFn: async () => (await getComparedRow(project.id, opts, row.key!)) ?? null,
        enabled: open && !!row.key,
    });
    const { cells } = whole.data ?? row;
    return (
        <div className="grid gap-2">
            <p className="text-sm text-text-secondary">{t("inventory:compare.sentence", { what: t(`inventory:compare.why.${row.status}`) })}</p>
            <DataList items={hosts.map((h, i) => ({ label: h.hostname, value: <Whole cell={cells[i]} host={h} /> }))} />
            {row.key && !whole.data && (
                <Button size="sm" variant="outline" className="w-fit" loading={whole.isFetching} onClick={() => setOpen(true)}>
                    {t("inventory:compare.showWhole")}
                </Button>
            )}
            <InlineError error={whole.error} onRetry={() => void whole.refetch()} />
            {whole.data === null && <p className="text-sm text-text-secondary">{t("inventory:compare.rowGone")}</p>}
        </div>
    );
}

function Whole({ cell, host }: { cell: ComparedCell | undefined; host: ComparedHost }) {
    const t = useT();
    if (!cell) return null;
    if (cell.state !== "present") return <Absent cell={cell} host={host} />;
    const notes = [
        cell.count && t("inventory:compare.fromProcesses", { count: cell.count }),
        cell.values_omitted && t("inventory:compare.valuesOmitted", { count: cell.values_omitted }),
        cell.value_truncated && t("inventory:compare.valuesCut"),
        cell.incomplete && t("inventory:compare.mayMiss"),
    ].filter(Boolean);
    return (
        <div className="grid gap-1 whitespace-pre-wrap">
            {(cell.values ?? []).map((v, i) => (
                <div key={i}>
                    <Value value={v} />
                </div>
            ))}
            {notes.length > 0 && <div className="text-xs text-text-muted">{notes.join(t("inventory:compare.semicolon"))}</div>}
        </div>
    );
}
