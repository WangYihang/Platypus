import type { ReactNode } from "react";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import { field } from "@/components/tableField";
import { Alert } from "@/components/ui/alert";
import type { DiskSpaceDeleted, DiskSpaceKnown, DiskSpaceResult } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { FIXED_TABLE } from "@/lib/useTableState";

import FileLink from "../plugins/shared/FileLink";
import Tree from "./Tree";

const COUNT = new Intl.NumberFormat("en");

const STOPPED: Record<NonNullable<DiskSpaceResult["stopped_after"]>, string> = {
    time: "10 minutes",
    directories: "5 million directories",
    hard_links: "5 million files with several names",
};

const KNOWN: Record<string, string> = {
    journal: "Journal of systemd",
    logs: "Logs",
    package_cache: "Cache of the package manager",
    containers: "Containers, with images and volumes",
    container_images: "Container images",
    container_volumes: "Container volumes",
    core_dumps: "Dumps of crashed programs",
    kernels: "Kernels and their modules",
};

// The lists are short and come with the largest first.
const fixed = { sort: undefined, search: undefined };
const size = { ...fixed, className: "w-32 tabular-nums", phone: "beside" } as const;

type Sized = DiskSpaceResult["largest_files"][number];
type Crowded = DiskSpaceResult["most_entries"][number];

const DELETED: readonly CompleteColumn<DiskSpaceDeleted>[] = [
    field("path", "Deleted file", { ...fixed, primary: true, mono: true, className: "wrap-anywhere" }),
    field("process", "Still open in", { ...fixed, phone: "below", cell: (d) => <Holder file={d} /> }),
    field("bytes", "Size", { ...size, cell: (d) => formatBytes(d.bytes) }),
];
const FILES: readonly CompleteColumn<Sized>[] = [
    field("path", "File", { ...fixed, primary: true, cell: (f) => <span className="text-xs"><FileLink path={f.path} /></span> }),
    field("bytes", "Size", { ...size, cell: (f) => formatBytes(f.bytes) }),
];
const PLACES: readonly CompleteColumn<DiskSpaceKnown>[] = [
    field("kind", "What", { ...fixed, primary: true, text: (k) => KNOWN[k.kind] ?? k.kind }),
    field("path", "Directory", { ...fixed, phone: "below", cell: (k) => <span className="text-xs"><FileLink path={k.path} /></span> }),
    field("bytes", "Size", { ...size, cell: (k) => formatBytes(k.bytes) }),
];
const CROWDED: readonly CompleteColumn<Crowded>[] = [
    field("path", "Directory", { ...fixed, primary: true, cell: (d) => <span className="text-xs"><FileLink path={d.path} /></span> }),
    field("entries", "Entries", { ...size, cell: (d) => COUNT.format(d.entries) }),
];

/** What a search found. */
export default function Result({ result: r }: { result: DiskSpaceResult }) {
    const fs = r.file_system;
    return (
        <div className="flex flex-col gap-7">
            <Limits result={r} />
            <Section title="Largest first" aside={`${COUNT.format(r.files)} files in ${COUNT.format(r.directories)} directories`}>
                <div className="overflow-hidden rounded-lg border border-border py-1">
                    <Tree dir={r.tree} path={fs.mountpoint} total={fs.used_bytes} />
                </div>
                <p className="mt-2 text-xs text-text-secondary">
                    Found: {formatBytes(r.found_bytes)}. Deleted but still open: {formatBytes(r.deleted_bytes)}. Not explained: {formatBytes(r.unexplained_bytes)}, such as
                    files below a mount, snapshots, and what the file system needs itself.
                </p>
            </Section>
            {r.deleted.length > 0 && (
                <Section title="Deleted, but still open" aside={some(r.deleted.length, r.deleted_files, formatBytes(r.deleted_bytes))}>
                    <DataTable
                        mode="complete"
                        id="disk-space-deleted"
                        noun="file"
                        state={FIXED_TABLE}
                        rows={r.deleted}
                        // Two deleted files can have had the same path.
                        rowID={(d) => `${d.path} ${d.pid} ${d.bytes}`}
                        columns={DELETED}
                        empty={null}
                        notice={<p className="text-xs text-text-secondary">The space is free once the program is restarted.</p>}
                    />
                </Section>
            )}
            {r.known.length > 0 && (
                <Section title="Places that grow" aside="One can be inside another">
                    <DataTable mode="complete" id="disk-space-known" noun="place" state={FIXED_TABLE} rows={r.known} rowID={(k) => k.path} columns={PLACES} empty={null} />
                </Section>
            )}
            {r.largest_files.length > 0 && (
                <Section title="Largest files">
                    <DataTable mode="complete" id="disk-space-files" noun="file" state={FIXED_TABLE} rows={r.largest_files} rowID={(f) => f.path} columns={FILES} empty={null} />
                </Section>
            )}
            {r.most_entries.length > 0 && (
                <Section title="Most files in one directory" aside={fs.inodes > 0 && `${COUNT.format(fs.inodes_used)} of ${COUNT.format(fs.inodes)} inodes used`}>
                    <DataTable mode="complete" id="disk-space-crowded" noun="directory" state={FIXED_TABLE} rows={r.most_entries} rowID={(d) => d.path} columns={CROWDED} empty={null} />
                </Section>
            )}
        </div>
    );
}

const some = (shown: number, all: number, bytes: string) => (all > shown ? `The ${shown} largest of ${COUNT.format(all)}, ${bytes} in all` : `${bytes} in all`);

/** What the numbers leave out. */
function Limits({ result: r }: { result: DiskSpaceResult }) {
    const notes: ReactNode[] = [];
    if (!r.agent_is_root) notes.push("The agent does not run as root: it sees fewer directories, and only its own deleted files.");
    if (r.unreadable_directories > 0) {
        notes.push(`${COUNT.format(r.unreadable_directories)} ${r.unreadable_directories === 1 ? "directory" : "directories"} could not be read and are not in the sizes.`);
    }
    if (r.shared_blocks) notes.push("Snapshots of Btrfs share blocks, so the sizes can add up to more than is used.");
    return (
        <>
            {r.stopped_after && (
                <Alert tone="warning" title={`Stopped after ${STOPPED[r.stopped_after]}`}>
                    All sizes are at least what is shown.
                </Alert>
            )}
            {notes.length > 0 && (
                <Alert>
                    {notes.map((n, i) => (
                        <p key={i}>{n}</p>
                    ))}
                </Alert>
            )}
        </>
    );
}

function Holder({ file: d }: { file: DiskSpaceDeleted }) {
    return (
        <>
            <Mono>{d.process || "?"}</Mono> (PID {d.pid})
            {d.service && (
                <>
                    {" "}
                    in {d.container ? "container" : "service"} <Mono>{d.service}</Mono>
                </>
            )}
            {d.processes > 1 && ` and ${d.processes - 1} more`}
        </>
    );
}
