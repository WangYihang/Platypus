import { useCallback, useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Terminal } from "lucide-react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable from "@/components/DataTable";
import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Input } from "@/components/ui/input";
import { useCurrentProject } from "@/layout/ProjectShell";
import {
    type ListRecordingsResponse,
    type RecordingStatus,
    type TerminalRecording,
    deleteRecording,
    fetchRecordingCastBlob,
    getRecordingDownloadURL,
    listRecordings,
    updateRecording,
} from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useHostFilter } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { sortOf, useTableState } from "@/lib/useTableState";

import PreviewOverlay from "./recordings/PreviewOverlay";
import { RECORDING_FILTERS, recordingColumns } from "./recordings/recordingColumns";
import RecordingDetail from "./recordings/RecordingDetail";
import RecordingPolicyNotice, { emptyRecordingsDescription } from "./recordings/RecordingPolicyNotice";

const NEWEST = { id: "started_at", desc: true };

// RecordingsPage is the project's recorded terminal sessions. A recording
// opens a still of it beneath its row, and plays in PreviewOverlay.
export default function RecordingsPage() {
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const [previewing, setPreviewing] = useState<TerminalRecording | null>(null);
    const [renaming, setRenaming] = useState<TerminalRecording | null>(null);
    const [renameDraft, setRenameDraft] = useState("");
    const [deleting, setDeleting] = useState<TerminalRecording | null>(null);

    const state = useTableState(RECORDING_FILTERS, NEWEST);
    const { q, filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    // <a download> cannot send an Authorization header, so the browser gets
    // the fetched bytes, or a presigned bucket URL where there is one.
    const download = useCallback(
        async (rec: TerminalRecording) => {
            try {
                await saveRecording(project.id, rec);
            } catch (e) {
                toast.error(`download: ${humanizeError(e)}`);
            }
        },
        [project.id],
    );
    const columns = useMemo(
        () =>
            recordingColumns({
                host,
                onPreview: setPreviewing,
                onDownload: (rec) => void download(rec),
                onRename: (rec) => {
                    setRenameDraft(rec.title || "");
                    setRenaming(rec);
                },
                onDelete: setDeleting,
            }),
        [host, download],
    );
    const sort = sortOf(state, columns, NEWEST);
    const query = {
        q: q.trim(),
        status: filters.status[0] as RecordingStatus | undefined,
        hostId: filters.host_id[0],
        sort: sort.id,
        desc: sort.desc,
    };
    const page = usePagedList<TerminalRecording, ListRecordingsResponse>(
        qk.recordings(project.id, query),
        (cursor) => listRecordings(project.id, { ...query, cursor, limit: 50 }),
        { keepPrevious: true },
    );
    const refresh = () => queryClient.invalidateQueries({ queryKey: qk.recordings(project.id) });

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

    return (
        <PageBody>
            <RecordingPolicyNotice policy={page.first} />
            <DataTable<TerminalRecording>
                key={project.id}
                mode="server"
                id="recordings"
                noun="recording"
                state={state}
                columns={columns}
                page={page}
                total={page.first?.total}
                rowID={(rec) => rec.id}
                detail={(rec) => <RecordingDetail rec={rec} onPreview={() => setPreviewing(rec)} />}
                search="Search title, shell, host or operator"
                refreshable
                empty={
                    <StateView
                        state="empty"
                        icon={<Terminal />}
                        title="No recordings yet"
                        description={emptyRecordingsDescription(page.first)}
                    />
                }
            />

            {previewing && (
                <PreviewOverlay
                    rec={previewing}
                    projectId={project.id}
                    onClose={() => setPreviewing(null)}
                    onDownload={() => void download(previewing)}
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

async function saveRecording(projectID: string, rec: TerminalRecording) {
    const a = document.createElement("a");
    const presigned = await getRecordingDownloadURL(projectID, rec.id);
    if (presigned) {
        a.href = presigned;
        a.rel = "noopener";
        a.click();
        return;
    }
    const url = URL.createObjectURL(await fetchRecordingCastBlob(projectID, rec.id));
    a.href = url;
    a.download = `${rec.title || rec.id}.cast`;
    a.click();
    URL.revokeObjectURL(url);
}
