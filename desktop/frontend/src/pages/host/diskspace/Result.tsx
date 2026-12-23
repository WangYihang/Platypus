import { type ReactNode, useMemo } from "react";

import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import Section from "@/components/Section";
import { field } from "@/components/tableField";
import { type T, t, useT, word } from "@/i18n";
import Trans from "@/i18n/Trans";
import { Alert } from "@/components/ui/alert";
import type { DiskSpaceDeleted, DiskSpaceKnown, DiskSpaceResult } from "@/lib/api";
import { formatBytes, formatCount } from "@/lib/format";
import { FIXED_TABLE } from "@/lib/useTableState";

import FileLink from "../plugins/shared/FileLink";
import Tree from "./Tree";

// The lists are short and come with the largest first.
const fixed = { sort: undefined, search: undefined };
const size = { ...fixed, className: "w-32 tabular-nums", phone: "beside" } as const;

type Sized = DiskSpaceResult["largest_files"][number];
type Crowded = DiskSpaceResult["most_entries"][number];

const columns = (t: T) => ({
    deleted: [
        field("path", t("diskSpace:deleted.file"), { ...fixed, primary: true, mono: true, className: "wrap-anywhere" }),
        field("process", t("diskSpace:deleted.openIn"), { ...fixed, phone: "below", cell: (d) => <Holder file={d} /> }),
        field("bytes", t("diskSpace:files.size"), { ...size, cell: (d) => formatBytes(d.bytes) }),
    ] satisfies CompleteColumn<DiskSpaceDeleted>[],
    files: [
        field("path", t("diskSpace:files.file"), { ...fixed, primary: true, cell: (f) => <span className="text-xs"><FileLink path={f.path} /></span> }),
        field("bytes", t("diskSpace:files.size"), { ...size, cell: (f) => formatBytes(f.bytes) }),
    ] satisfies CompleteColumn<Sized>[],
    known: [
        field("kind", t("diskSpace:known.what"), { ...fixed, primary: true, text: (k) => word("diskSpace:known.kind", k.kind) }),
        field("path", t("diskSpace:crowded.directory"), { ...fixed, phone: "below", cell: (k) => <span className="text-xs"><FileLink path={k.path} /></span> }),
        field("bytes", t("diskSpace:files.size"), { ...size, cell: (k) => formatBytes(k.bytes) }),
    ] satisfies CompleteColumn<DiskSpaceKnown>[],
    crowded: [
        field("path", t("diskSpace:crowded.directory"), { ...fixed, primary: true, cell: (d) => <span className="text-xs"><FileLink path={d.path} /></span> }),
        field("entries", t("diskSpace:crowded.entries"), { ...size, cell: (d) => formatCount(d.entries) }),
    ] satisfies CompleteColumn<Crowded>[],
});

/** What a search found. */
export default function Result({ result: r }: { result: DiskSpaceResult }) {
    const t = useT();
    const fs = r.file_system;
    const { deleted, files, known, crowded } = useMemo(() => columns(t), [t]);
    return (
        <div className="flex flex-col gap-7">
            <Limits result={r} />
            <Section title={t("diskSpace:largest.title")} aside={t("diskSpace:largest.counts", { files: formatCount(r.files), directories: formatCount(r.directories) })}>
                <div className="overflow-hidden rounded-lg border border-border py-1">
                    <Tree dir={r.tree} path={fs.mountpoint} total={fs.used_bytes} />
                </div>
                <p className="mt-2 text-xs text-text-secondary">
                    {t("diskSpace:largest.sums", {
                        found: formatBytes(r.found_bytes), deleted: formatBytes(r.deleted_bytes), unexplained: formatBytes(r.unexplained_bytes),
                    })}
                </p>
            </Section>
            {r.deleted.length > 0 && (
                <Section title={t("diskSpace:deleted.title")} aside={some(r.deleted.length, r.deleted_files, formatBytes(r.deleted_bytes))}>
                    <DataTable
                        mode="complete"
                        id="disk-space-deleted"
                        // i18n-ignore: the shared table makes its sentences from it
                        noun="file"
                        state={FIXED_TABLE}
                        rows={r.deleted}
                        // Two deleted files can have had the same path.
                        rowID={(d) => `${d.path} ${d.pid} ${d.bytes}`}
                        columns={deleted}
                        empty={null}
                        notice={<p className="text-xs text-text-secondary">{t("diskSpace:deleted.why")}</p>}
                    />
                </Section>
            )}
            {r.known.length > 0 && (
                <Section title={t("diskSpace:known.title")} aside={t("diskSpace:known.aside")}>
                    <DataTable
                        mode="complete"
                        id="disk-space-known"
                        // i18n-ignore: the shared table makes its sentences from it
                        noun="place"
                        state={FIXED_TABLE} rows={r.known} rowID={(k) => k.path} columns={known} empty={null} />
                </Section>
            )}
            {r.largest_files.length > 0 && (
                <Section title={t("diskSpace:files.title")}>
                    <DataTable
                        mode="complete"
                        id="disk-space-files"
                        // i18n-ignore: the shared table makes its sentences from it
                        noun="file"
                        state={FIXED_TABLE} rows={r.largest_files} rowID={(f) => f.path} columns={files} empty={null} />
                </Section>
            )}
            {r.most_entries.length > 0 && (
                <Section title={t("diskSpace:crowded.title")} aside={fs.inodes > 0 && t("diskSpace:crowded.inodes", { used: formatCount(fs.inodes_used), all: formatCount(fs.inodes) })}>
                    <DataTable
                        mode="complete"
                        id="disk-space-crowded"
                        // i18n-ignore: the shared table makes its sentences from it
                        noun="directory"
                        state={FIXED_TABLE} rows={r.most_entries} rowID={(d) => d.path} columns={crowded} empty={null} />
                </Section>
            )}
        </div>
    );
}

const some = (shown: number, all: number, bytes: string) => 
    all > shown ? t("diskSpace:deleted.someOf", { shown, all: formatCount(all), size: bytes }) : t("diskSpace:deleted.all", { size: bytes });

/** What the numbers leave out. */
function Limits({ result: r }: { result: DiskSpaceResult }) {
    const t = useT();
    const notes: ReactNode[] = [];
    if (!r.agent_is_root) notes.push(t("diskSpace:notes.notRoot"));
    if (r.unreadable_directories > 0) {
        notes.push(t("diskSpace:notes.unreadable", { count: r.unreadable_directories, n: formatCount(r.unreadable_directories) }));
    }
    if (r.shared_blocks) notes.push(t("diskSpace:notes.shared"));
    return (
        <>
            {r.stopped_after && (
                <Alert tone="warning" title={t("diskSpace:stopped.title", { limit: t(`diskSpace:stopped.after.${r.stopped_after}`) })}>
                    {t("diskSpace:stopped.why")}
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
    const t = useT();
    const where = !d.service ? "holder" : d.container ? "container" : "service";
    return (
        <>
            <Trans
                k={`diskSpace:deleted.${where}`}
                values={{ process: d.process || "?", pid: d.pid, service: d.service ?? "" }}
                parts={{ mono: <Mono /> }}
            />
            {d.processes > 1 && ` ${t("diskSpace:deleted.more", { n: d.processes - 1 })}`}
        </>
    );
}
