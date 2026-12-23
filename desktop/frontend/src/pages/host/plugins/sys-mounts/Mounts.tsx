import { useMemo, useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import { systemOf } from "@/lib/hostSystem";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import { type T, useT, word } from "@/i18n";

interface Mount {
    source?: string;
    mountpoint?: string;
    fstype?: string;
    options?: string;
    readOnly?: boolean;
    nosuid?: boolean;
    nodev?: boolean;
    noexec?: boolean;
    pseudo?: boolean;
}

interface FstabEntry {
    source?: string;
    mountpoint?: string;
    fstype?: string;
    options?: string;
    mounted?: boolean;
}

interface ListMountsResponse extends PluginAnswer {
    mounts?: Mount[];
    fstab?: FstabEntry[];
}

const flags = (m: Mount) =>
    [m.readOnly && "ro", m.nosuid && "nosuid", m.nodev && "nodev", m.noexec && "noexec"].filter((f) => !!f) as string[];

const mountColumns = (t: T): readonly CompleteColumn<Mount>[] => [
    field("mountpoint", t("system:columns.mountedOn"), { primary: true, mono: true }),
    field("source", t("system:columns.source"), { mono: true, cut: true, phone: "left" }),
    field("fstype", t("system:columns.type"), { mono: true, filter: true, phone: "right" }),
    {
        id: "flags",
        header: t("system:mounts.flags"),
        phone: "below",
        cell: (m) => (
            <span className="inline-flex flex-wrap gap-1">
                {flags(m).map((f) => (
                    <Badge key={f} tone="warning">
                        {f}
                    </Badge>
                ))}
            </span>
        ),
        filter: { values: flags },
    },
    field("options", t("system:mounts.options"), { mono: true, cut: true }),
];

const fstabColumns = (t: T): readonly CompleteColumn<FstabEntry>[] => [
    field("mountpoint", t("system:mounts.mountpoint"), { primary: true, mono: true }),
    field("source", t("system:columns.source"), { mono: true, cut: true, phone: "left" }),
    field("fstype", t("system:columns.type"), { mono: true, filter: true, phone: "right" }),
    field("options", t("system:mounts.options"), { mono: true, cut: true }),
    field("mounted", t("system:mounts.mountedColumn"), {
        text: (f) => (f.mounted ? "yes" : "no"),
        label: (v) => word("system:shared.yesNo", v),
        filter: true,
        phone: "beside",
        cell: (f) => (
            <Badge tone={f.mounted ? "success" : "warning"}>
                {t(f.mounted ? "system:mounts.mounted" : "system:mounts.notMounted")}
            </Badge>
        ),
    }),
];

type View = "mounts" | "fstab";

export function Mounts(plugin: PluginUIProps) {
    const t = useT();
    const columns = useMemo(() => ({ mounts: mountColumns(t), fstab: fstabColumns(t) }), [t]);
    const [view, setView] = useState<View>("mounts");
    const list = {
        plugin,
        method: "list_mounts",
        request: (on: readonly string[]) => ({
            include_pseudo: on.includes("include_pseudo"),
            include_active_fstab: on.includes("include_active_fstab"),
        }),
        search: t("system:mounts.search"),
    };
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            {systemOf(plugin.hostOS).linux && (
                <ViewTabs
                    value={view}
                    onChange={setView}
                    options={[
                        { value: "mounts", label: t("system:mounts.title") },
                        { value: "fstab", label: "fstab" }, // i18n-ignore: a file
                    ]}
                />
            )}
            {view === "mounts" ? (
                <PluginTable<ListMountsResponse, Mount>
                    {...list}
                    id="mounts"
                    noun="mount"
                    toggles={[{ id: "include_pseudo", label: t("system:mounts.includePseudo") }]}
                    rowsFrom={(r) => r.mounts}
                    rowID={(m) => JSON.stringify(m)}
                    columns={columns.mounts}
                    empty={t("system:mounts.none")}
                />
            ) : (
                <PluginTable<ListMountsResponse, FstabEntry>
                    {...list}
                    id="fstab"
                    noun="entry"
                    toggles={[{ id: "include_active_fstab", label: t("system:mounts.includeMounted") }]}
                    rowsFrom={(r) => r.fstab}
                    rowID={(f) => JSON.stringify(f)}
                    columns={columns.fstab}
                    empty={t("system:mounts.noneInFstab")}
                />
            )}
        </div>
    );
}
