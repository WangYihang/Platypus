import { Link } from "react-router-dom";

import type { CompleteColumn } from "@/components/DataTable";
import UsageBar from "@/components/UsageBar";

import { formatBytes } from "../../format";
import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { linkClass, useMayOpen } from "../shared/FileLink";
import { field } from "@/components/tableField";
import PluginTable, { type PluginAnswer } from "../shared/PluginTable";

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

const COLUMNS: readonly CompleteColumn<Filesystem>[] = [
    field("mountpoint", "Mounted on", { primary: true, mono: true, cell: (f) => <SpaceLink fs={f} /> }),
    field("source", "Filesystem", { mono: true, phone: "below" }),
    field("fstype", "Type", { mono: true, filter: true }),
    field("sizeBytes", "Size", { search: undefined, phone: "left", cell: (f) => formatBytes(f.sizeBytes) }),
    field("usedBytes", "Used", { search: undefined, cell: (f) => formatBytes(f.usedBytes) }),
    field("availableBytes", "Available", { search: undefined, cell: (f) => formatBytes(f.availableBytes) }),
    field("percentUsed", "Usage", {
        search: undefined,
        phone: "right",
        cell: (f) => <UsageBar value={f.percentUsed} label={`Usage of ${f.mountpoint}`} />,
    }),
];

// Leads to what uses the space, where the caller may see it.
function SpaceLink({ fs }: { fs: Filesystem }) {
    const { host } = useHostContext();
    if (!useMayOpen() || host.os !== "linux" || !fs.source.startsWith("/dev/")) return fs.mountpoint;
    return (
        <Link to={`../disk-space?mount=${encodeURIComponent(fs.mountpoint)}`} relative="path" title="What uses the space" className={linkClass}>
            {fs.mountpoint}
        </Link>
    );
}

const TOGGLES = [{ id: "pseudo", label: "Include pseudo file systems" }];

export function Filesystems(plugin: PluginUIProps) {
    return (
        <PluginTable<ListFilesystemsResponse, Filesystem>
            plugin={plugin}
            method="list_filesystems"
            id="filesystems"
            noun="file system"
            toggles={TOGGLES}
            request={(on) => ({ skip_pseudo: !on.includes("pseudo") })}
            rowsFrom={(r) => r.filesystems}
            // One can be mounted over another at the same place.
            rowID={(f) => `${f.mountpoint} ${f.source}`}
            columns={COLUMNS}
            refreshMs={60_000}
            empty="No file systems"
        />
    );
}
