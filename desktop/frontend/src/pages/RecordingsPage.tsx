import { useCallback, useEffect, useMemo, useState } from "react";
import { useOnValueChange } from "@/lib/useOnValueChange";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { toast } from "sonner";

import FilterToolbar from "../components/FilterToolbar";
import { icons } from "../lib/icons";
import { useCurrentProject } from "../layout/ProjectShell";
import { font, palette, space } from "../layout/theme";
import {
    RecordingStatus,
    TerminalRecording,
    deleteRecording,
    getRecordingDownloadURL,
    listRecordings,
    updateRecording,
} from "../lib/api";
import { getSession } from "../lib/auth";
import { humanizeError } from "../lib/humanizeError";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import PreviewOverlay from "./recordings/PreviewOverlay";
import RecordingCard from "./recordings/RecordingCard";
import RecordingPolicyNotice, {
    emptyRecordingsDescription,
} from "./recordings/RecordingPolicyNotice";
import StateView from "@/components/StateView";
import InlineError from "@/components/InlineError";
import { PageBody } from "@/components/PageShell";
import OptionSelect from "@/components/OptionSelect";
import ConfirmDialog from "@/components/ConfirmDialog";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";

const PAGE_SIZE = 24;

// /projects/:slug/recordings — paginated card grid of terminal session
// recordings. Card → preview opens an asciinema player in a vanilla
// modal (PreviewOverlay).
export default function RecordingsPage() {
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const [pageStack, setPageStack] = useState<(string | undefined)[]>([undefined]);

    const [statusFilter, setStatusFilter] = useState<RecordingStatus | "">("");
    const [query, setQuery] = useState("");
    const [debouncedQuery, setDebouncedQuery] = useState("");

    const [previewing, setPreviewing] = useState<TerminalRecording | null>(null);
    const [renaming, setRenaming] = useState<TerminalRecording | null>(null);
    const [renameDraft, setRenameDraft] = useState("");
    const [deleting, setDeleting] = useState<TerminalRecording | null>(null);

    // Debounce search so each keystroke doesn't fire a list request.
    useEffect(() => {
        const t = setTimeout(() => setDebouncedQuery(query.trim()), 250);
        return () => clearTimeout(t);
    }, [query]);

    const currentCursor = pageStack[pageStack.length - 1];
    const pageNumber = pageStack.length;

    // Stable identity — the nested object literal made this a new
    // array on every render, so the refresh callback below never
    // memoised.
    const recordingsKey = useMemo(
        () =>
            [
                "recordings",
                project.id,
                {
                    cursor: currentCursor ?? null,
                    status: statusFilter || null,
                    q: debouncedQuery || null,
                },
            ] as const,
        [project.id, currentCursor, statusFilter, debouncedQuery],
    );

    const recordingsQuery = useQuery({
        queryKey: recordingsKey,
        queryFn: () =>
            listRecordings(project.id, {
                cursor: currentCursor,
                limit: PAGE_SIZE,
                status: statusFilter || undefined,
                q: debouncedQuery || undefined,
            }),
    });
    const items = recordingsQuery.data?.items ?? null;
    const total = recordingsQuery.data?.total ?? 0;
    const nextCursor = recordingsQuery.data?.next_cursor ?? null;
    const loading = recordingsQuery.isFetching;
    const error = recordingsQuery.error;

    const refresh = useCallback(
        () =>
            queryClient.invalidateQueries({ queryKey: recordingsKey }),
        [queryClient, recordingsKey],
    );

    // Reset to page 1 whenever the filter or query changes. Same
    // shape as RPCTable: the dependencies are the trigger, the body
    // reads none of them.
    useOnValueChange(`${project.id}:${statusFilter}:${debouncedQuery}`, () => {
        setPageStack([undefined]);
    });

    const handleNextPage = () => {
        if (!nextCursor) return;
        setPageStack((p) => [...p, nextCursor]);
    };

    const handlePrevPage = () => {
        if (pageStack.length <= 1) return;
        setPageStack((p) => p.slice(0, -1));
    };

    const handleDelete = async (rec: TerminalRecording) => {
        await deleteRecording(project.id, rec.id);
        toast.success("Recording deleted");
        void refresh();
    };

    const handleRename = async () => {
        if (!renaming) return;
        await updateRecording(project.id, renaming.id, { title: renameDraft });
        toast.success("Recording renamed");
        setRenaming(null);
        void refresh();
    };

    // <a download> can't carry an Authorization header, so we fetch the blob
    // and trigger a synthetic anchor click — unless the server hands out a
    // presigned bucket URL, which the browser can download directly.
    const downloadRecording = async (rec: TerminalRecording) => {
        try {
            const presigned = await getRecordingDownloadURL(project.id, rec.id);
            if (presigned) {
                const a = document.createElement("a");
                a.href = presigned;
                a.rel = "noopener";
                a.click();
                return;
            }
            const session = getSession();
            if (!session) throw new Error("not logged in");
            const r = await fetch(
                `${session.serverURL}/api/v1/projects/${project.id}/recordings/${rec.id}/cast?download=1`,
                {
                    headers: { Authorization: "Bearer " + session.sessionToken },
                },
            );
            if (!r.ok) throw new Error(`${r.status}: ${await r.text()}`);
            const blob = await r.blob();
            const url = URL.createObjectURL(blob);
            const a = document.createElement("a");
            a.href = url;
            a.download = `${rec.title || rec.id}.cast`;
            a.click();
            URL.revokeObjectURL(url);
        } catch (e) {
            toast.error(`download: ${humanizeError(e)}`);
        }
    };

    return (
        <PageBody>
            <FilterToolbar
                search={{
                    value: query,
                    onChange: setQuery,
                    placeholder: "Search title / shell / host",
                    minWidth: 280,
                }}
                filters={
                    <OptionSelect
                        aria-label="Status"
                        size="sm"
                        className="min-w-[150px]"
                        value={statusFilter}
                        onChange={(v) => setStatusFilter(v as RecordingStatus | "")}
                        options={[{ value: "", label: "All statuses" }, "completed", "recording", "failed"]}
                    />
                }
                count={countLabel(items === null ? null : total, pageNumber)}
                refreshLoading={loading}
                onRefresh={() => refresh()}
            />

            <RecordingPolicyNotice policy={recordingsQuery.data} />
            {items && <InlineError error={error} onRetry={() => refresh()} />}
            {!items && (
                <StateView state="loading" what="recordings" error={error} onRetry={() => refresh()} />
            )}
            {items?.length === 0 && (
                <NoRecordings
                    filtered={debouncedQuery !== "" || statusFilter !== ""}
                    policy={recordingsQuery.data}
                    onClear={() => {
                        setQuery("");
                        setStatusFilter("");
                    }}
                />
            )}
            {items && items.length > 0 && (
                <div
                    style={{
                        display: "grid",
                        gridTemplateColumns: "repeat(auto-fill, minmax(320px, 1fr))",
                        gap: space[4],
                    }}
                >
                    {items.map((rec) => (
                        <RecordingCard
                            key={rec.id}
                            rec={rec}
                            projectId={project.id}
                            onPreview={() => setPreviewing(rec)}
                            onRename={() => {
                                setRenameDraft(rec.title || "");
                                setRenaming(rec);
                            }}
                            onDelete={() => setDeleting(rec)}
                            onDownload={() => downloadRecording(rec)}
                        />
                    ))}
                </div>
            )}

            {items && items.length > 0 && (
                <div
                    style={{
                        display: "flex",
                        justifyContent: "center",
                        alignItems: "center",
                        gap: space[3],
                        marginTop: space[6],
                    }}
                >
                    <Button
                        size="sm"
                        variant="outline"
                        disabled={pageStack.length <= 1 || loading}
                        onClick={handlePrevPage}
                    >
                        <ChevronLeft className="size-3.5" /> Previous
                    </Button>
                    <span style={{ fontSize: font.size.xs, color: palette.textSecondary }}>
                        Page {pageNumber}
                    </span>
                    <Button
                        size="sm"
                        variant="outline"
                        disabled={!nextCursor || loading}
                        onClick={handleNextPage}
                    >
                        Next <ChevronRight className="size-3.5" />
                    </Button>
                </div>
            )}

            {previewing && (
                <PreviewOverlay
                    rec={previewing}
                    projectId={project.id}
                    onClose={() => setPreviewing(null)}
                    onDownload={() => downloadRecording(previewing)}
                />
            )}

            <FormDialog
                open={renaming !== null}
                onOpenChange={(o) => !o && setRenaming(null)}
                title="Rename recording"
                description="Give this session a memorable label so you can find it later."
                submitLabel="Save"
                onSubmit={handleRename}
            >
                <Field label="Title">
                    <Input
                        placeholder="rotating wp creds on web-04"
                        value={renameDraft}
                        onChange={(e) => setRenameDraft(e.target.value)}
                        autoFocus
                    />
                </Field>
            </FormDialog>

            <ConfirmDialog
                open={deleting !== null}
                onOpenChange={(o) => !o && setDeleting(null)}
                title="Delete recording?"
                description="This removes the .cast file from disk and the audit row. This action can't be undone."
                confirmLabel="Delete"
                destructive
                onConfirm={() => deleting && handleDelete(deleting)}
            />
        </PageBody>
    );
}

function countLabel(total: number | null, page: number): string {
    if (total === null) return "";
    const sessions = `${total.toLocaleString()} session${total === 1 ? "" : "s"}`;
    return total > PAGE_SIZE ? `${sessions} · page ${page} of ${Math.ceil(total / PAGE_SIZE)}` : sessions;
}

// NoRecordings says why there is nothing to list.
function NoRecordings({
    filtered,
    policy,
    onClear,
}: {
    filtered: boolean;
    policy: Parameters<typeof emptyRecordingsDescription>[0];
    onClear: () => void;
}) {
    if (filtered) return <StateView state="no-match" what="recordings" onClear={onClear} />;
    return (
        <StateView
            state="empty"
            icon={<icons.shell className="size-5" />}
            title="No recordings yet"
            description={emptyRecordingsDescription(policy)}
        />
    );
}
