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
    type RecordingKind,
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
import { useAccess } from "@/lib/useAccess";
import { sortOf, useTableState } from "@/lib/useTableState";

import PreviewOverlay from "./recordings/PreviewOverlay";
import { RECORDING_FILTERS, recordingColumns } from "./recordings/recordingColumns";
import RecordingDetail from "./recordings/RecordingDetail";
import RecordingPolicyNotice, { emptyRecordingsDescription } from "./recordings/RecordingPolicyNotice";
import { useT } from "@/i18n";
import type { StillHere } from "@/components/useAction";

const NEWEST = { id: "started_at", desc: true };

// RecordingsPage is the project's recorded terminals and desktops. A recording
// opens a still of it beneath its row, and plays in PreviewOverlay.
export default function RecordingsPage() {
    const t = useT();
    const project = useCurrentProject();
    const queryClient = useQueryClient();
    const [previewing, setPreviewing] = useState<TerminalRecording | null>(null);
    const [renaming, setRenaming] = useState<TerminalRecording | null>(null);
    const [renameDraft, setRenameDraft] = useState("");
    const [deleting, setDeleting] = useState<TerminalRecording | null>(null);

    const state = useTableState(RECORDING_FILTERS, NEWEST);
    const { q, filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    const readsInput = useAccess(project.id).can("recordings:read-input");
    const download = useCallback(
        async (rec: TerminalRecording, withInput = false) => {
            try {
                await saveRecording(project.id, rec, withInput);
            } catch (e) {
                toast.error(t("recordings:downloadFailed", { error: humanizeError(e) }));
            }
        },
        [t, project.id],
    );
    const columns = useMemo(
        () =>
            recordingColumns(t, {
                host,
                onPreview: setPreviewing,
                onDownload: (rec) => void download(rec),
                onDownloadWithInput: readsInput ? (rec) => void download(rec, true) : undefined,
                onRename: (rec) => {
                    setRenameDraft(rec.title || "");
                    setRenaming(rec);
                },
                onDelete: setDeleting,
            }),
        [t, host, download, readsInput],
    );
    const sort = sortOf(state, columns, NEWEST);
    const query = {
        q: q.trim(),
        status: filters.status[0] as RecordingStatus | undefined,
        kind: filters.kind[0] as RecordingKind | undefined,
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
        toast.success(t("recordings:deleted"));
        void refresh();
    };

    const handleRename = async (here: StillHere) => {
        if (!renaming) return;
        await updateRecording(project.id, renaming.id, { title: renameDraft });
        toast.success(t("recordings:renamed"));
        if (here()) setRenaming(null);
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
                search={t("recordings:search")}
                empty={
                    <StateView
                        state="empty"
                        icon={<Terminal />}
                        title={t("recordings:empty.title")}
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
                    onDownloadWithInput={readsInput ? () => void download(previewing, true) : undefined}
                />
            )}

            <FormDialog
                open={renaming !== null}
                onOpenChange={(o) => !o && setRenaming(null)}
                title={t("recordings:rename.title")}
                description={t("recordings:rename.description")}
                submitLabel={t("common:actions.save")}
                onSubmit={handleRename}
            >
                <Field label={t("recordings:rename.name")}>
                    <Input
                        placeholder={t("recordings:rename.example")}
                        value={renameDraft}
                        onChange={(e) => setRenameDraft(e.target.value)}
                        autoFocus
                    />
                </Field>
            </FormDialog>

            <ConfirmDialog
                open={deleting !== null}
                onOpenChange={(o) => !o && setDeleting(null)}
                title={t("recordings:delete.title")}
                description={t("recordings:delete.description")}
                confirmLabel={t("common:actions.delete")}
                destructive
                onConfirm={() => deleting && handleDelete(deleting)}
            />
        </PageBody>
    );
}

// <a download> cannot send an Authorization header, so the browser gets the
// fetched bytes. A presigned bucket URL, where there is one, is only for the
// complete file.
async function saveRecording(projectID: string, rec: TerminalRecording, withInput: boolean) {
    const a = document.createElement("a");
    const presigned = withInput && (await getRecordingDownloadURL(projectID, rec.id));
    if (presigned) {
        a.href = presigned;
        a.rel = "noopener";
        a.click();
        return;
    }
    const url = URL.createObjectURL(await fetchRecordingCastBlob(projectID, rec.id, withInput));
    a.href = url;
    a.download = `${rec.title || rec.id}.cast`;
    a.click();
    URL.revokeObjectURL(url);
}
