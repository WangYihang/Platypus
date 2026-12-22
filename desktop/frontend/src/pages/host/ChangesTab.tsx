import { GitCompareArrows } from "lucide-react";
import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import DataTable, { type ServerColumn } from "@/components/DataTable";
import DayField from "@/components/DayField";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { useCurrentProject } from "@/layout/ProjectShell";
import { hostHref } from "@/layout/nav";
import { type ChangeDetail, type HostChangesPage, type InventoryChange, listHostChanges } from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { dayToUnix } from "@/lib/time";
import { useTableState } from "@/lib/useTableState";

import { CHANGE_LABEL, KIND_LABEL, fieldLabel, happened, recordedSince, viewOf } from "./changes/changes";
import type { PluginUIProps } from "./plugins/registry";
import { text } from "./plugins/shared/details";
import { filterOptions } from "./plugins/shared/flags";
import HiddenValue from "./plugins/shared/HiddenValue";
import { RedactionNotice } from "./plugins/shared/InventoryNotice";

const FILTERS = ["change", "kind", "severity", "user", "since", "until"] as const;

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

const SEVERITIES = ["critical", "high", "medium", "low", "info"].map((value) => ({ value, label: capital(value) }));

const COLUMNS: ServerColumn<InventoryChange>[] = [
    { id: "title", header: "What", primary: true, className: "whitespace-normal wrap-anywhere", cell: (c) => c.title },
    {
        id: "change",
        header: "Change",
        phone: "beside",
        filter: { options: filterOptions(CHANGE_LABEL) },
        // Appearing or going is no warning by itself; the severity may be.
        cell: (c) => <Badge>{CHANGE_LABEL[c.change]}</Badge>,
    },
    {
        id: "fields",
        header: "Fields",
        phone: "below",
        className: "whitespace-normal text-text-secondary",
        cell: (c) => (c.change === "changed" ? c.fields.map((f) => fieldLabel(f.field)).join(", ") : ""),
    },
    {
        id: "kind",
        header: "Area",
        phone: "left",
        className: "text-text-secondary",
        filter: { options: filterOptions(KIND_LABEL) },
        cell: (c) => KIND_LABEL[c.kind],
    },
    {
        id: "user",
        header: "User",
        phone: "left",
        className: "text-text-secondary max-md:pl-2",
        filter: { single: true, mono: true, more: true, text: "User name" },
        cell: (c) => c.user || <span className="max-md:hidden">—</span>,
    },
    {
        id: "severity",
        header: "Worst flag",
        phone: "left",
        className: "max-md:pl-2",
        filter: { more: true, options: SEVERITIES },
        cell: (c) =>
            c.severity === "info" ? (
                <span className="text-text-muted max-md:hidden">None</span>
            ) : (
                <Badge tone={severityTone(c.severity)}>{capital(c.severity)}</Badge>
            ),
    },
    {
        id: "seen",
        header: "When",
        phone: "below",
        className: "text-text-secondary",
        cell: (c) => (
            <>
                <RelativeTime value={new Date(c.seen_at_unix * 1000)} className="block" />
                <span className="text-xs">{happened(c)}</span>
            </>
        ),
    },
];

// ChangesTab is what appeared, went or changed on the host between two
// collections (#453), the last seen first.
export default function ChangesTab({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) {
    const project = useCurrentProject();
    const state = useTableState(FILTERS);
    const { change, kind, severity, user, since, until } = state.filters;
    const end = dayToUnix(until[0] ?? "", true);
    const filter = {
        q: state.q.trim(),
        change,
        kind,
        severity,
        user: user[0],
        since: dayToUnix(since[0] ?? "", false),
        until: end && end + 1,
    };
    const page = usePagedList<InventoryChange, HostChangesPage>(
        [...qk.hostChanges(projectID, hostID), filter],
        (cursor) => listHostChanges(projectID, hostID, filter, cursor),
        { enabled: active, keepPrevious: true },
    );
    const day = (id: "since" | "until", label: string) => (
        <DayField label={label} value={state.filters[id][0] ?? ""} onChange={(v) => state.setFilter(id, v ? [v] : [])} />
    );
    const recorded = page.first && recordedSince(page.first.since_unix);
    const limited = page.first?.limited?.map((k) => KIND_LABEL[k]).join(", ");
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <RedactionNotice redaction={page.first?.redaction} masked={page.first?.masked_values} hidden="Commands are hidden" />
            <DataTable<InventoryChange>
                mode="server"
                id="host-changes"
                noun="change"
                state={state}
                columns={COLUMNS}
                page={page}
                rowID={(c) => c.id}
                search="Search what, path or user"
                toolbar={
                    <>
                        {day("since", "Since")}
                        {day("until", "Until")}
                    </>
                }
                detail={(c) => <Details change={c} slug={project.slug} />}
                empty={
                    <StateView
                        state="empty"
                        icon={<GitCompareArrows />}
                        title="No changes yet"
                        description="Each collection of autostart, containers, the environment and SSH is compared with the one before. The first has nothing to be compared with."
                    />
                }
            />
            {recorded && (
                <p className="text-xs text-text-secondary">
                    {recorded} {limited && `${limited}: the host has more than is compared, so some changes are missing. `}
                    Who made a change is not known, and what came and went between two collections is not seen.
                </p>
            )}
        </div>
    );
}

function Details({ change: c, slug }: { change: InventoryChange; slug: string }) {
    return (
        <DataList
            items={[
                ...c.fields.map((f) => ({ label: fieldLabel(f.field), value: <Difference detail={f} both={c.change === "changed"} /> })),
                ...text("Path or name", c.place && <span className="font-mono wrap-anywhere">{c.place}</span>),
                ...text("File changed", c.host_time_unix && `${new Date(c.host_time_unix * 1000).toLocaleString()}, by the host's clock`),
                {
                    label: "Now",
                    value: (
                        <Link className="text-info hover:underline" to={hostHref(slug, c.host_id, viewOf(c))}>
                            Open {KIND_LABEL[c.kind]}
                        </Link>
                    ),
                },
            ]}
        />
    );
}

function Difference({ detail: { before, after, cut, omitted }, both }: { detail: ChangeDetail; both: boolean }) {
    const value = (v?: string) => (v ? <span className="whitespace-pre-wrap"><HiddenValue value={v} /></span> : <span className="text-text-muted">None</span>);
    if (omitted) return <span className="text-text-secondary">Changed. The values are not kept.</span>;
    return (
        <>
            {both ? (
                <div className="grid grid-cols-[minmax(0,1fr)] gap-x-3 gap-y-1 md:grid-cols-[auto_minmax(0,1fr)]">
                    <span className="text-text-secondary">Before</span>
                    {value(before)}
                    <span className="text-text-secondary">After</span>
                    {value(after)}
                </div>
            ) : (
                value(after || before)
            )}
            {cut && <div className="text-xs text-text-secondary">Only the start is kept.</div>}
        </>
    );
}
