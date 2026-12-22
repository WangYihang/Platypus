import { useState } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import ViewTabs from "@/components/ViewTabs";

import type { PluginUIProps } from "../registry";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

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

const MOUNTS: readonly CompleteColumn<Mount>[] = [
    field("mountpoint", "Mounted on", { primary: true, mono: true }),
    field("source", "Source", { mono: true, cut: true, phone: "left" }),
    field("fstype", "Type", { mono: true, filter: true, phone: "right" }),
    {
        id: "flags",
        header: "Flags",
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
    field("options", "Options", { mono: true, cut: true }),
];

const FSTAB: readonly CompleteColumn<FstabEntry>[] = [
    field("mountpoint", "Mountpoint", { primary: true, mono: true }),
    field("source", "Source", { mono: true, cut: true, phone: "left" }),
    field("fstype", "Type", { mono: true, filter: true, phone: "right" }),
    field("options", "Options", { mono: true, cut: true }),
    field("mounted", "Mounted", {
        text: (f) => (f.mounted ? "Yes" : "No"),
        filter: true,
        phone: "beside",
        cell: (f) => <Badge tone={f.mounted ? "success" : "warning"}>{f.mounted ? "Mounted" : "Not mounted"}</Badge>,
    }),
];

type View = "mounts" | "fstab";

const PSEUDO = [{ id: "include_pseudo", label: "Include pseudo file systems" }];
const ACTIVE = [{ id: "include_active_fstab", label: "Include mounted entries" }];

export function Mounts(plugin: PluginUIProps) {
    const [view, setView] = useState<View>("mounts");
    const list = {
        plugin,
        method: "list_mounts",
        request: (on: readonly string[]) => ({
            include_pseudo: on.includes("include_pseudo"),
            include_active_fstab: on.includes("include_active_fstab"),
        }),
        search: "Search path, source or option",
    };
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "mounts", label: "Mounts" },
                    { value: "fstab", label: "fstab" },
                ]}
            />
            {view === "mounts" ? (
                <PluginTable<ListMountsResponse, Mount>
                    {...list}
                    id="mounts"
                    noun="mount"
                    toggles={PSEUDO}
                    rowsFrom={(r) => r.mounts}
                    rowID={(m) => JSON.stringify(m)}
                    columns={MOUNTS}
                    empty="No mounts but pseudo file systems"
                />
            ) : (
                <PluginTable<ListMountsResponse, FstabEntry>
                    {...list}
                    id="fstab"
                    noun="entry"
                    toggles={ACTIVE}
                    rowsFrom={(r) => r.fstab}
                    rowID={(f) => JSON.stringify(f)}
                    columns={FSTAB}
                    empty="No fstab entry that is not mounted. Only Linux has the file"
                />
            )}
        </div>
    );
}
