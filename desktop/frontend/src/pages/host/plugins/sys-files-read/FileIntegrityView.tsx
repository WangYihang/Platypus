import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { FileCheck, ShieldCheck } from "lucide-react";

import DataTable from "@/components/DataTable";
import Disclosure from "@/components/Disclosure";
import LoadMoreButton from "@/components/LoadMoreButton";
import OptionSelect from "@/components/OptionSelect";
import Section from "@/components/Section";
import StateView from "@/components/StateView";

import { Button } from "@/components/ui/button";
import {
    type FileVersion,
    type HostFileIntegrity,
    acceptFileChanges,
    getFileIntegrity,
    listFileChanges,
    listWatchedFiles,
    refreshFileIntegrity,
} from "@/lib/api";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { FIXED_TABLE, useTableState } from "@/lib/useTableState";
import { counted } from "@/lib/nouns";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import type { HostProps } from "../shared/AuditView";
import AcceptDialog from "./AcceptDialog";
import FileChangeDetails from "./FileChangeDetails";
import { ReviewBadge, changeColumns, fileColumns } from "./fileColumns";
import { whatChanged } from "./fileStates";
import { locale, useT } from "@/i18n";

const NO_FILTERS: readonly never[] = [];

// FileIntegrityView is what changed in the important files of the host, and
// which are watched (#466).
export default function FileIntegrityView({ projectID, hostID, active }: PluginUIProps) {
    const t = useT();
    const host = { projectID, hostID, active };
    const queryKey = qk.hostFileIntegrity(projectID, hostID);
    const query = useQuery({ queryKey, queryFn: () => getFileIntegrity(projectID, hostID), enabled: active });
    const head = query.data;
    if (!head) return <StateView state="loading" what={t("collected:integrity.what")} error={query.error} onRetry={query.refetch} />;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                {...host}
                kind="file_integrity"
                audit={head}
                query={query}
                queryKey={queryKey}
                collect={async () => ({ files: (await refreshFileIntegrity(projectID, hostID)).files, findings: undefined })}
                collected={({ files }) => counted(t, "file", files, files)}
            />
            {head.collected ? (
                <>
                    <Changes {...host} />
                    <Files {...host} head={head} />
                    <Coverage head={head} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<FileCheck />}
                    title={t("collected:integrity.notYet")}
                    description={t("collected:integrity.notYetWhy")}
                />
            )}
        </div>
    );
}

function Changes({ projectID, hostID, active }: HostProps) {
    const t = useT();
    const columns = useMemo(() => changeColumns(t), [t]);
    const queryClient = useQueryClient();
    const queryKey = qk.hostFileIntegrity(projectID, hostID);
    const mayAccept = useHostContext().access.can("inventory:accept");
    const [show, setShow] = useState("open");
    const [accepting, setAccepting] = useState<FileVersion[] | null>(null);
    const [done, setDone] = useState(0);
    const review = show === "open" ? "open" : undefined;
    const page = usePagedList([...queryKey, "changes", show], (cursor) => listFileChanges(projectID, hostID, { review }, cursor), {
        enabled: active,
    });
    return (
        <Section
            title={t("collected:integrity.changes")}
            aside={
                <OptionSelect
                    aria-label={t("collected:integrity.which")}
                    size="sm"
                    value={show}
                    onChange={setShow}
                    options={[
                        { value: "open", label: t("collected:integrity.reviews.open") },
                        { value: "all", label: t("collected:integrity.all") },
                    ]}
                />
            }
        >
            <DataTable<FileVersion>
                // A new table after accepting: what was selected is done.
                key={`${show} ${done}`}
                mode="server"
                id="file-changes"
                noun="change"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                rowID={(v) => v.id}
                detail={(v) => <FileChangeDetails projectID={projectID} version={v} against="accepted" />}
                selection={
                    mayAccept && show === "open"
                        ? {
                              label: (v) => v.path,
                              actions: (rows) => (
                                  <Button size="sm" onClick={() => setAccepting(rows)}>
                                      {t("collected:integrity.accept.do")}
                                  </Button>
                              ),
                          }
                        : undefined
                }
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title={t(show === "open" ? "collected:integrity.noneOpen" : "collected:integrity.noneAtAll")}
                        description={show === "open" ? t("collected:integrity.noneOpenWhy") : undefined}
                    />
                }
            />
            {accepting && (
                <AcceptDialog
                    what={
                        accepting.length === 1
                            ? t("collected:integrity.accept.file", { path: accepting[0]!.path })
                            : counted(t, "change", accepting.length, accepting.length)
                    }
                    accept={(note) =>
                        acceptFileChanges(
                            projectID,
                            hostID,
                            accepting.map((v) => v.id),
                            note,
                        )
                    }
                    onClose={() => setAccepting(null)}
                    onAccepted={() => {
                        setDone((n) => n + 1);
                        void queryClient.invalidateQueries({ queryKey });
                    }}
                />
            )}
        </Section>
    );
}

function Files({ projectID, hostID, active, head }: HostProps & { head: HostFileIntegrity }) {
    const t = useT();
    const columns = useMemo(() => fileColumns(t), [t]);
    const state = useTableState(NO_FILTERS);
    const q = state.q.trim();
    const page = usePagedList(
        [...qk.hostFileIntegrity(projectID, hostID), "files", q],
        (cursor) => listWatchedFiles(projectID, hostID, q, cursor),
        { enabled: active, keepPrevious: true },
    );
    return (
        <Section title={t("collected:integrity.watched")} aside={t("collected:integrity.watchedCount", { count: head.files, n: head.not_reviewed })}>
            <DataTable<FileVersion>
                mode="server"
                id="watched-files"
                noun="file"
                state={state}
                columns={columns}
                page={page}
                totalUnfiltered={head.files}
                rowID={(v) => v.path}
                search={t("collected:integrity.search")}
                detail={(v) => <History projectID={projectID} hostID={hostID} path={v.path} />}
                empty={<StateView state="empty" title={t("collected:integrity.noFiles")} />}
            />
        </Section>
    );
}

// History is every kept version of a file, the last first.
function History({ projectID, hostID, path }: { projectID: string; hostID: string; path: string }) {
    const t = useT();
    const page = usePagedList([...qk.hostFileIntegrity(projectID, hostID), "history", path], (cursor) =>
        listFileChanges(projectID, hostID, { path }, cursor),
    );
    if (!page.items) return <StateView state="loading" what={t("collected:integrity.versions")} error={page.error} onRetry={page.refetch} />;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
            {page.items.map((v) => (
                <Disclosure
                    key={v.id}
                    summary={
                        <>
                            <span className="min-w-0 flex-1 basis-60">{whatChanged(v)}</span>
                            <ReviewBadge review={v.review} />
                            <span className="text-xs text-text-secondary">{new Date(v.seen_at_unix * 1000).toLocaleString(locale())}</span>
                        </>
                    }
                >
                    <FileChangeDetails projectID={projectID} version={v} against="previous" />
                </Disclosure>
            ))}
            {page.hasMore && <LoadMoreButton onClick={page.loadMore} loading={page.loadingMore} />}
        </div>
    );
}

function Coverage({ head }: { head: HostFileIntegrity }) {
    const t = useT();
    const warnings = [...head.warnings, ...head.unread.map((u) => ({ code: "unread", path: u.path, message: u.reason }))];
    return (
        <AuditCoverage
            audit={{ warnings, counts: {} }}
            counts={{}}
            one={t("collected:integrity.unreadPath")}
            many={t("collected:integrity.unreadPaths")}
            none={t("collected:integrity.allRead")}
        >
            {t("collected:integrity.coverage")}
        </AuditCoverage>
    );
}
