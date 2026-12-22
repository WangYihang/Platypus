import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import { hostHref } from "@/layout/nav";
import type { ChangeDetail, InventoryChange } from "@/lib/api";

import HiddenValue from "../plugins/shared/HiddenValue";
import { text } from "../plugins/shared/details";
import { KIND_LABEL, fieldLabel, viewOf } from "./changes";

// ChangeDetails are the fields of a change before and after, and the way to
// what is there now.
export default function ChangeDetails({ change: c, slug }: { change: InventoryChange; slug: string }) {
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
