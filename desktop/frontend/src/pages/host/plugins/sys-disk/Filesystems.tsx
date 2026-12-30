import { Link } from "react-router-dom";
import { useMemo } from "react";

import type { CompleteColumn } from "@/components/DataTable";
import UsageBar from "@/components/UsageBar";
import { getHostSysInfo } from "@/lib/api";
import { systemOf } from "@/lib/hostSystem";

import { isDrive } from "../../files/paths";
import { formatBytes } from "../../format";
import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { linkClass } from "../shared/FileLink";
import { field, without } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";
import { type T, useT } from "@/i18n";

interface Filesystem {
    source: string;
    fstype: string;
    mountpoint: string;
    sizeBytes: number;
    usedBytes: number;
    availableBytes: number;
    percentUsed: number;
}

interface ListFilesystemsResponse extends PluginAnswer {
    filesystems?: Filesystem[];
}

const columns = (t: T): readonly CompleteColumn<Filesystem>[] => [
    field("mountpoint", t("system:columns.mountedOn"), { primary: true, mono: true, cell: (f) => <SpaceLink fs={f} /> }),
    field("source", t("system:disks.filesystem"), { mono: true, phone: "below" }),
    field("fstype", t("system:columns.type"), { mono: true, filter: true }),
    field("sizeBytes", t("system:columns.size"), { search: undefined, phone: "left", cell: (f) => formatBytes(f.sizeBytes) }),
    field("usedBytes", t("system:disks.used"), { search: undefined, cell: (f) => formatBytes(f.usedBytes) }),
    field("availableBytes", t("system:disks.available"), { search: undefined, cell: (f) => formatBytes(f.availableBytes) }),
    field("percentUsed", t("system:disks.usage"), {
        search: undefined,
        phone: "right",
        cell: (f) => <UsageBar value={f.percentUsed} label={t("system:disks.usageOf", { path: f.mountpoint })} />,
    }),
];

// volumesInFolders are the volumes of a Windows host that have no letter but a
// folder of a drive. Its plugin lists only drives; the agent knows both.
async function volumesInFolders(projectID: string, hostID: string): Promise<Filesystem[]> {
    const { disks = [] } = await getHostSysInfo(projectID, hostID);
    return disks
        .filter((d) => !isDrive(d.mountpoint ?? ""))
        .map(({ mountpoint = "", device = "", fstype = "", total_bytes: size = 0, used_bytes: used = 0 }) => ({
            mountpoint,
            source: device,
            fstype,
            sizeBytes: size,
            usedBytes: used,
            availableBytes: size - used,
            percentUsed: size > 0 ? Math.round((used / size) * 100) : 0,
        }));
}

// Leads to what uses the space, where the caller may see it.
function SpaceLink({ fs }: { fs: Filesystem }) {
    const t = useT();
    const { host, access } = useHostContext();
    if (!access.can("files:read") || host.os !== "linux" || !fs.source.startsWith("/dev/")) return fs.mountpoint;
    return (
        <Link to={`../disk-space?mount=${encodeURIComponent(fs.mountpoint)}`} relative="path" title={t("system:disks.whatUses")} className={linkClass}>
            {fs.mountpoint}
        </Link>
    );
}

export function Filesystems(plugin: PluginUIProps) {
    const t = useT();
    const { posix } = systemOf(plugin.hostOS);
    return (
        <PluginTable<ListFilesystemsResponse, Filesystem>
            plugin={plugin}
            method="list_filesystems"
            id="filesystems"
            noun="file system"
            toggles={posix ? [{ id: "pseudo", label: t("system:mounts.includePseudo") }] : undefined}
            request={(on) => ({ skip_pseudo: !on.includes("pseudo") })}
            rowsFrom={(r) => r.filesystems}
            more={posix ? undefined : () => volumesInFolders(plugin.projectID, plugin.hostID)}
            // One can be mounted over another at the same place.
            rowID={(f) => `${f.mountpoint} ${f.source}`}
            // A drive of Windows is its own mount point.
            columns={useMemo(() => (posix ? columns(t) : without(columns(t), "source", "fstype")), [t, posix])}
            refreshMs={60_000}
            empty={t("system:disks.none")}
        />
    );
}
