import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import CopyButton from "@/components/CopyButton";
import DataList, { type DataListItem } from "@/components/DataList";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { hostHref } from "@/layout/nav";
import type { Project } from "@/lib/api";
import { type BulkExecOutput, type BulkTaskHost, type BulkTaskKind, getBulkTaskHost } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { lookOnlyRefusal } from "@/lib/lookOnly";
import { qk } from "@/lib/queryKeys";
import { clockTime, formatSeconds } from "@/lib/time";

import ConnectionResult from "./ConnectionResult";
import PackageChanges from "./PackageChanges";
import { RemovedPaths } from "./removedPaths";
import SSHKeyFiles from "./SSHKeyFiles";
import { HOST_OUTCOMES, decodeOutput, hostOutcome, hostSentence, outcomeLabel } from "./tasks";
import { t } from "@/i18n";

// HostResultSheet is all that is known of one host of a task. A command's
// output, which can be long, is only loaded here.
export default function HostResultSheet({
    project,
    taskID,
    kind,
    view,
    folder,
    seq,
    state,
    onClose,
}: {
    project: Project;
    taskID: string;
    kind: BulkTaskKind;
    /** The view of the host that the task was about. */
    view?: string;
    /** That is a folder of the host. */
    folder: boolean;
    seq: number;
    /** As the list knows it; when it changes the host is read again. */
    state: string;
    onClose: () => void;
}) {
    const { data: host, error, refetch } = useQuery({
        queryKey: qk.bulkTaskHost(project.id, taskID, seq, state),
        queryFn: () => getBulkTaskHost(project.id, taskID, seq),
        placeholderData: keepPreviousData,
    });
    return (
        <Sheet open onOpenChange={(o) => !o && onClose()}>
            <SheetContent className="w-full overflow-y-auto sm:max-w-2xl" data-testid="host-result">
                <SheetHeader className="pr-12">
                    <SheetTitle className="flex flex-wrap items-center gap-3 text-lg">
                        <span className="min-w-0 break-words">{host?.hostname || t("common:column.host")}</span>
                        {host && (
                            <Badge tone={HOST_OUTCOMES[hostOutcome(host)].tone} dot className="text-sm font-normal">
                                {outcomeLabel(hostOutcome(host))}
                            </Badge>
                        )}
                    </SheetTitle>
                    <SheetDescription className="text-text-secondary empty:hidden">
                        {host && hostSentence(kind, host)}
                    </SheetDescription>
                </SheetHeader>
                {host ? (
                    <>
                        <div className="flex flex-col gap-4 px-4">
                            <DataList items={facts(kind, host)} />
                            {host.connection && <ConnectionResult check={host.connection} />}
                            {host.result && <Output result={host.result} errorsFirst={host.state === "failed"} />}
                            {host.packages && <PackageChanges updates={host.packages} />}
                            {host.removed && <RemovedPaths removed={host.removed} />}
                            {host.ssh_keys && <SSHKeyFiles changes={host.ssh_keys} />}
                        </div>
                        <SheetFooter>
                            <Button asChild variant="outline" size="sm" className="w-fit">
                                <Link to={hostHref(project.slug, host.host_id, view)}>{folder ? t("tasks:removed.folder") : t("common:openHost")}</Link>
                            </Button>
                        </SheetFooter>
                    </>
                ) : (
                    <StateView state="loading" what={t("tasks:result")} error={error} onRetry={refetch} />
                )}
            </SheetContent>
        </Sheet>
    );
}

function facts(kind: BulkTaskKind, h: BulkTaskHost): DataListItem[] {
    const out: DataListItem[] = [];
    if (h.exit_code !== undefined) out.push({ label: t("common:column.exitCode"), value: h.exit_code });
    if (h.started_at_ms) out.push({ label: t("common:column.started"), value: clockTime(h.started_at_ms) });
    if (h.finished_at_ms) out.push({ label: t("common:column.ended"), value: clockTime(h.finished_at_ms) });
    const took = hostTook(h);
    if (took) out.push({ label: t("common:column.took"), value: took });
    if (h.file) {
        const mono = (s: string) => <span className="font-mono text-xs break-all">{s}</span>;
        out.push({ label: t("tasks:file.path"), value: mono(h.file.path) }, { label: "SHA256", value: mono(h.file.sha256) });
        if (h.file.copy) out.push({ label: t("tasks:file.copy"), value: mono(h.file.copy) });
    }
    // The sentence is for people; the server's own words help to look
    // further.
    if (h.error && h.exit_code === undefined && !h.connection && !lookOnlyRefusal(h.error) && !hostSentence(kind, h).includes(h.error)) {
        out.push({ label: t("tasks:reported"), value: <span className="font-mono text-xs break-all">{h.error}</span> });
    }
    return out;
}

/** How long a host took, once it has ended. */
export function hostTook(h: BulkTaskHost): string | undefined {
    if (!h.started_at_ms || !h.finished_at_ms) return undefined;
    const ms = h.finished_at_ms - h.started_at_ms;
    return ms < 1000 ? t("tasks:underSecond") : formatSeconds(ms / 1000);
}

function Output({ result, errorsFirst }: { result: BulkExecOutput; errorsFirst: boolean }) {
    if (!result.stdout && !result.stderr) return <p className="text-sm text-text-secondary">{t("tasks:printedNothing")}</p>;
    const streams = [
        <Stream key="out" name="stdout" b64={result.stdout} cut={result.stdout_truncated} bytes={result.stdout_bytes} />,
        <Stream key="err" name="stderr" b64={result.stderr} cut={result.stderr_truncated} bytes={result.stderr_bytes} />,
    ];
    return errorsFirst ? streams.reverse() : streams;
}

function Stream({ name, b64, cut, bytes }: { name: string; b64?: string; cut?: boolean; bytes?: number }) {
    if (!b64) return null;
    const text = decodeOutput(b64);
    return (
        <section aria-label={name}>
            <div className="mb-1 flex items-center justify-between gap-2 text-sm text-text-secondary">
                <h3>
                    <span className="font-mono">{name}</span>
                    {cut && t("tasks:cut", { size: formatBytes(bytes) })}
                </h3>
                <CopyButton iconOnly text={text} label={t("tasks:copyStream", { stream: name })} />
            </div>
            <pre className="max-h-[60dvh] overflow-auto rounded-md border border-border bg-surface p-3 font-mono text-xs break-all whitespace-pre-wrap">
                {text}
            </pre>
        </section>
    );
}
