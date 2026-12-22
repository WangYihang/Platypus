// Mounts tab — shared across sys-mounts-{linux,darwin,windows}.
// `list_mounts` returns two arrays in the same response:
//   mounts[]  — currently active kernel mounts
//   fstab[]   — /etc/fstab rows (linux only; empty on darwin/windows)
//
// Operators usually want one or the other; we surface a segmented
// toggle. The fstab tab is hidden when the response carries no
// fstab entries (i.e. on darwin / windows) — better than showing
// an "always empty" view.

import { useState } from "react";

import RPCTable, { type Column } from "../shared/RPCTable";
import { palette, space } from "../../../../layout/theme";
import type { PluginUIProps } from "../registry";
import ViewTabs from "@/components/ViewTabs";
import { Badge } from "@/components/ui/badge";

interface Mount {
    source?: string;
    mountpoint?: string;
    fstype?: string;
    options?: string;
    readOnly?: boolean;
    nosuid?: boolean;
    nodev?: boolean;
    noexec?: boolean;
    fsId?: string;
    pseudo?: boolean;
}

interface FstabEntry {
    source?: string;
    mountpoint?: string;
    fstype?: string;
    options?: string;
    dump?: number;
    pass?: number;
    mounted?: boolean;
}

interface ListMountsResponse {
    mounts?: Mount[];
    fstab?: FstabEntry[];
    error?: string;
}

const MOUNT_COLUMNS: ReadonlyArray<Column<Mount>> = [
    { field: "mountpoint", label: "Mounted on", primary: true, mono: true },
    {
        field: "source",
        label: "Source",
        mono: true,
        truncate: true,
        render: (row) => row.source || "—",
    },
    { field: "fstype", label: "Type", mono: true },
    {
        field: "readOnly",
        label: "Flags",
        render: (row) => (
            <span className="inline-flex flex-wrap gap-1">
                {row.readOnly ? <Badge tone="warning">ro</Badge> : null}
                {row.nosuid ? <Badge tone="warning">nosuid</Badge> : null}
                {row.nodev ? <Badge tone="warning">nodev</Badge> : null}
                {row.noexec ? <Badge tone="warning">noexec</Badge> : null}
                {!row.readOnly && !row.nosuid && !row.nodev && !row.noexec
                    ? "—"
                    : null}
            </span>
        ),
    },
    {
        field: "options",
        label: "Options",
        mono: true,
        truncate: true,
        render: (row) => row.options || "—",
    },
    {
        field: "pseudo",
        label: "Kind",
        render: (row) => (row.pseudo ? "pseudo" : "real"),
    },
];

const FSTAB_COLUMNS: ReadonlyArray<Column<FstabEntry>> = [
    { field: "mountpoint", label: "Mountpoint", primary: true, mono: true },
    {
        field: "source",
        label: "Source",
        mono: true,
        truncate: true,
        render: (row) => row.source || "—",
    },
    { field: "fstype", label: "Type", mono: true },
    {
        field: "options",
        label: "Options",
        mono: true,
        truncate: true,
        render: (row) => row.options || "—",
    },
    {
        field: "mounted",
        label: "Mounted",
        render: (row) =>
            row.mounted ? (
                <span style={{ color: palette.success }}>yes</span>
            ) : (
                <span style={{ color: palette.warning }}>no</span>
            ),
    },
];

type View = "mounts" | "fstab";

export function Mounts({
    pluginID,
    projectID,
    agentID,
    active,
}: PluginUIProps & { pluginID: string }) {
    const [view, setView] = useState<View>("mounts");

    const requestForm = [
        {
            field: "include_pseudo",
            kind: "toggle" as const,
            label: "Include pseudo-FS",
            default: false,
        },
        {
            field: "include_active_fstab",
            kind: "toggle" as const,
            label: "Include mounted fstab rows",
            default: false,
        },
    ];
    const buildRequest = (form: Record<string, unknown>) => ({
        include_pseudo: Boolean(form.include_pseudo),
        include_active_fstab: Boolean(form.include_active_fstab),
    });

    return (
        <div style={{ display: "flex", flexDirection: "column", gap: space[3] }}>
            <ViewTabs
                value={view}
                onChange={setView}
                options={[
                    { value: "mounts", label: "Mounts" },
                    { value: "fstab", label: "fstab" },
                ]}
            />

            {view === "mounts" ? (
                <RPCTable<ListMountsResponse, Mount>
                    projectID={projectID}
                    agentID={agentID}
                    pluginID={pluginID}
                    method="list_mounts"
                    active={active}
                    requestForm={requestForm}
                    buildRequest={buildRequest}
                    rowsFrom={(r) => r.mounts ?? []}
                    rowKey={(m, idx) =>
                        `${m.mountpoint ?? ""}-${m.source ?? ""}-${idx}`
                    }
                    columns={MOUNT_COLUMNS}
                    refreshMs={0}
                    emptyText="No mounts (toggle 'Include pseudo-FS' to see virtual mounts)."
                />
            ) : (
                <RPCTable<ListMountsResponse, FstabEntry>
                    projectID={projectID}
                    agentID={agentID}
                    pluginID={pluginID}
                    method="list_mounts"
                    active={active}
                    requestForm={requestForm}
                    buildRequest={buildRequest}
                    rowsFrom={(r) => r.fstab ?? []}
                    rowKey={(f, idx) =>
                        `${f.mountpoint ?? ""}-${f.source ?? ""}-${idx}`
                    }
                    columns={FSTAB_COLUMNS}
                    refreshMs={0}
                    emptyText="No fstab entries (linux only; empty on darwin/windows)."
                />
            )}
        </div>
    );
}
