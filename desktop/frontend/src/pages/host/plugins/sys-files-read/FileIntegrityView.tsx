import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { FileCheck, ShieldCheck } from "lucide-react";

import DataTable from "@/components/DataTable";
import Disclosure from "@/components/Disclosure";
import LoadMoreButton from "@/components/LoadMoreButton";
import OptionSelect from "@/components/OptionSelect";
import Section from "@/components/Section";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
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
import { plural } from "@/pages/fleet/agentUpgrades";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import type { HostProps } from "../shared/AuditView";
import AcceptDialog from "./AcceptDialog";
import FileChangeDetails from "./FileChangeDetails";
import { CHANGE_COLUMNS, FILE_COLUMNS } from "./fileColumns";
import { REVIEW, whatChanged } from "./fileStates";

const NO_FILTERS: readonly never[] = [];

// FileIntegrityView is what changed in the important files of the host, and
// which are watched (#466).
export default function FileIntegrityView({ projectID, hostID, active }: PluginUIProps) {
    const host = { projectID, hostID, active };
    const queryKey = qk.hostFileIntegrity(projectID, hostID);
    const query = useQuery({ queryKey, queryFn: () => getFileIntegrity(projectID, hostID), enabled: active });
    const head = query.data;
    if (!head) return <StateView state="loading" what="the watched files" error={query.error} onRetry={query.refetch} />;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                {...host}
                kind="file_integrity"
                audit={head}
                query={query}
                queryKey={queryKey}
                collect={async () => ({ files: (await refreshFileIntegrity(projectID, hostID)).files, findings: undefined })}
                collected={({ files }) => plural(files, "file")}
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
                    title="The files were not looked at yet"
                    description="They are looked at when the agent connects, on a schedule, and with “Collect now”. What the first scan finds is only a baseline."
                />
            )}
        </div>
    );
}

function Changes({ projectID, hostID, active }: HostProps) {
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
            title="Changes"
            aside={
                <OptionSelect
                    aria-label="Which changes"
                    size="sm"
                    value={show}
                    onChange={setShow}
                    options={[
                        { value: "open", label: "To review" },
                        { value: "all", label: "All" },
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
                columns={CHANGE_COLUMNS}
                page={page}
                rowID={(v) => v.id}
                detail={(v) => <FileChangeDetails projectID={projectID} version={v} against="accepted" />}
                selection={
                    mayAccept && show === "open"
                        ? {
                              label: (v) => v.path,
                              actions: (rows) => (
                                  <Button size="sm" onClick={() => setAccepting(rows)}>
                                      Accept
                                  </Button>
                              ),
                          }
                        : undefined
                }
                empty={
                    <StateView
                        state="empty"
                        icon={<ShieldCheck />}
                        title={show === "open" ? "No change to review" : "No change since the first scan"}
                        description={show === "open" ? "What a package delivers, and what is put back, needs no review." : undefined}
                    />
                }
            />
            {accepting && (
                <AcceptDialog
                    what={accepting.length === 1 ? accepting[0]!.path : plural(accepting.length, "change")}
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
    const state = useTableState(NO_FILTERS);
    const q = state.q.trim();
    const page = usePagedList(
        [...qk.hostFileIntegrity(projectID, hostID), "files", q],
        (cursor) => listWatchedFiles(projectID, hostID, q, cursor),
        { enabled: active, keepPrevious: true },
    );
    return (
        <Section title="Watched files" aside={`${plural(head.files, "file")}, ${head.not_reviewed} from no package and never reviewed`}>
            <DataTable<FileVersion>
                mode="server"
                id="watched-files"
                noun="file"
                state={state}
                columns={FILE_COLUMNS}
                page={page}
                totalUnfiltered={head.files}
                rowID={(v) => v.path}
                search="Search path"
                detail={(v) => <History projectID={projectID} hostID={hostID} path={v.path} />}
                empty={<StateView state="empty" title="No watched file exists" />}
            />
        </Section>
    );
}

// History is every kept version of a file, the last first.
function History({ projectID, hostID, path }: { projectID: string; hostID: string; path: string }) {
    const page = usePagedList([...qk.hostFileIntegrity(projectID, hostID), "history", path], (cursor) =>
        listFileChanges(projectID, hostID, { path }, cursor),
    );
    if (!page.items) return <StateView state="loading" what="the versions" error={page.error} onRetry={page.refetch} />;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
            {page.items.map((v) => (
                <Disclosure
                    key={v.id}
                    summary={
                        <>
                            <span className="min-w-0 flex-1 basis-60">{whatChanged(v)}</span>
                            <Badge tone={REVIEW[v.review]?.tone}>{REVIEW[v.review]?.label ?? v.review}</Badge>
                            <span className="text-xs text-text-secondary">{new Date(v.seen_at_unix * 1000).toLocaleString()}</span>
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
    const warnings = [...head.warnings, ...head.unread.map((u) => ({ code: "unread", path: u.path, message: u.reason }))];
    return (
        <AuditCoverage
            audit={{ warnings, counts: {} }}
            counts={{}}
            one="path"
            many="paths"
            none="Every watched path could be read."
        >
            Looked at: accounts, sudo, SSH, PAM, scheduled jobs, services and the paths of the project&apos;s settings. A change that is
            undone between two scans is not seen, and nobody knows who made one. Somebody with root on the host can hide a change.
        </AuditCoverage>
    );
}
