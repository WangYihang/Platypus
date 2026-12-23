import { Link } from "react-router-dom";

import DataList from "@/components/DataList";
import { hostHref } from "@/layout/nav";
import type { ChangeDetail, InventoryChange } from "@/lib/api";

import HiddenValue from "../plugins/shared/HiddenValue";
import { text } from "../plugins/shared/details";
import { fieldLabel, kindLabel, viewOf } from "./changes";
import { locale, useT } from "@/i18n";

// ChangeDetails are the fields of a change before and after, and the way to
// what is there now.
export default function ChangeDetails({ change: c, slug }: { change: InventoryChange; slug: string }) {
    const t = useT();
    return (
        <DataList
            items={[
                ...c.fields.map((f) => ({ label: fieldLabel(f.field), value: <Difference detail={f} both={c.change === "changed"} /> })),
                ...text(t("host:changes.place"), c.place && <span className="font-mono wrap-anywhere">{c.place}</span>),
                ...text(t("host:changes.fileTime"), c.host_time_unix && t("host:time.host", { at: new Date(c.host_time_unix * 1000).toLocaleString(locale()) })),
                {
                    label: t("host:changes.now"),
                    value: (
                        <Link className="text-info hover:underline" to={hostHref(slug, c.host_id, viewOf(c))}>
                            {t("host:changes.open", { view: kindLabel(c.kind) })}
                        </Link>
                    ),
                },
            ]}
        />
    );
}

function Difference({ detail: { before, after, cut, omitted }, both }: { detail: ChangeDetail; both: boolean }) {
    const t = useT();
    const value = (v?: string) => (v ? <span className="whitespace-pre-wrap"><HiddenValue value={v} /></span> : <span className="text-text-muted">{t("host:changes.none")}</span>);
    if (omitted) return <span className="text-text-secondary">{t("host:changes.omitted")}</span>;
    return (
        <>
            {both ? (
                <div className="grid grid-cols-[minmax(0,1fr)] gap-x-3 gap-y-1 md:grid-cols-[auto_minmax(0,1fr)]">
                    <span className="text-text-secondary">{t("host:changes.before")}</span>
                    {value(before)}
                    <span className="text-text-secondary">{t("host:changes.after")}</span>
                    {value(after)}
                </div>
            ) : (
                value(after || before)
            )}
            {cut && <div className="text-xs text-text-secondary">{t("host:changes.cut")}</div>}
        </>
    );
}
