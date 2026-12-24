import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type ReactElement, useState } from "react";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import RelativeTime from "@/components/RelativeTime";
import UsageBar from "@/components/UsageBar";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type ServerBackupFile, type ServerBackupJob, deleteServerBackup, getServerBackupFile, linkServerBackup } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { palette } from "@/layout/theme";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";

import StartBackupDialog from "./StartBackupDialog";

const RUNNING_POLL_MS = 1_000;
// Another administrator may start one.
const IDLE_POLL_MS = 15_000;

// WebBackup makes a backup of the server in the background, and hands out its
// file for a day.
export default function WebBackup({ guide }: { guide: ReactElement }) {
    const t = useT();
    const { data: file, error, refetch } = useQuery({
        queryKey: qk.serverBackupFile(),
        queryFn: getServerBackupFile,
        refetchInterval: (q) => (q.state.data?.job?.state === "running" ? RUNNING_POLL_MS : IDLE_POLL_MS),
    });
    if (!file) return <InlineError error={error} what={t("admin:backup.web.loadFailed")} onRetry={refetch} />;
    if (!file.supported) return <p className="text-sm text-text-secondary"><Trans k="admin:backup.web.usePgDump" parts={{ guide }} /></p>;
    return (
        <div className="flex flex-col gap-3" data-testid="web-backup">
            <InlineError error={error} what={t("admin:backup.web.loadFailed")} onRetry={refetch} />
            {file.job && <JobState job={file.job} />}
            <p className="text-sm text-text-secondary">
                <Trans k="admin:backup.web.intro" values={{ hours: file.keep_hours }} parts={{ guide }} />
            </p>
            <Actions file={file} />
        </div>
    );
}

function Actions({ file }: { file: ServerBackupFile }) {
    const t = useT();
    const client = useQueryClient();
    const key = qk.serverBackupFile();
    const [dialog, setDialog] = useState<"start" | "delete">();
    const close = () => setDialog(undefined);
    // The browser saves the file, shows how far it is and can go on after a break.
    const download = useMutation({
        mutationFn: linkServerBackup,
        onSuccess: (link) => {
            const a = document.createElement("a");
            a.href = link;
            a.download = "";
            a.click();
            toast.success(t("admin:backup.web.downloading"));
        },
    });
    const { job } = file;
    const running = job?.state === "running";
    const done = job?.state === "done";
    const made = done && clockTime(job.ended_at);

    return (
        <>
            <div className="flex flex-wrap items-center gap-2">
                {done && (
                    <Button loading={download.isPending} onClick={() => download.mutate()}>
                        {t("admin:backup.web.download")}
                    </Button>
                )}
                {!running && (
                    <Button variant={done ? "outline" : "default"} onClick={() => setDialog("start")}>
                        {t(done ? "admin:backup.web.makeNew" : "admin:backup.web.make")}
                    </Button>
                )}
                {(running || done) && (
                    <Button variant="outline" onClick={() => setDialog("delete")}>
                        {t(running ? "admin:backup.web.stop" : "admin:backup.web.delete")}
                    </Button>
                )}
                {made && <span className="text-xs text-text-muted">{t("admin:backup.web.replaces", { time: made })}</span>}
            </div>
            <InlineError error={download.error} />
            {dialog === "start" && (
                <StartBackupDialog
                    minPassword={file.min_password}
                    onClose={close}
                    onStarted={(started) => {
                        client.setQueryData(key, started);
                        close();
                    }}
                />
            )}
            <DeleteDialog
                running={running}
                open={dialog === "delete"}
                onClose={close}
                onConfirm={async () => {
                    await deleteServerBackup();
                    await client.invalidateQueries({ queryKey: key });
                }}
            />
        </>
    );
}

function DeleteDialog({ running, open, onClose, onConfirm }: { running: boolean; open: boolean; onClose: () => void; onConfirm: () => Promise<void> }) {
    const t = useT();
    return (
        <ConfirmDialog
            open={open}
            onOpenChange={onClose}
            title={t(running ? "admin:backup.web.stopTitle" : "admin:backup.web.deleteTitle")}
            description={t(running ? "admin:backup.web.stopText" : "admin:backup.web.deleteText")}
            confirmLabel={t(running ? "admin:backup.web.stop" : "admin:backup.web.delete")}
            destructive
            onConfirm={onConfirm}
        />
    );
}

function JobState({ job }: { job: ServerBackupJob }) {
    const t = useT();
    switch (job.state) {
        case "running":
            return (
                <div className="flex flex-col gap-1.5 text-sm" role="status">
                    <span>{t(job.packed ? "admin:backup.web.packing" : "admin:backup.web.copying")}</span>
                    <UsageBar value={job.total ? (100 * job.packed) / job.total : 0} width={240} color={palette.textSecondary} label={t("admin:backup.title")} />
                    <span className="text-xs text-text-muted">{t("admin:backup.web.by", { user: job.username })}</span>
                </div>
            );
        case "done":
            return (
                <Alert tone="success" title={t("admin:backup.web.ready", { size: formatBytes(job.bytes) })}>
                    <Trans
                        k="admin:backup.web.readyMeta"
                        values={{ user: job.username }}
                        parts={{ time: <RelativeTime value={job.ended_at} />, expires: <RelativeTime value={job.expires_at} /> }}
                    />
                    {` ${t("admin:backup.web.counts")}`}
                    {job.recordings && ` ${t("admin:backup.web.withRecordings")}`}
                    {` ${t("admin:backup.web.keepSafe")}`}
                </Alert>
            );
        case "interrupted":
            return <Alert tone="danger" title={t("admin:backup.web.failedTitle")}>{t("admin:backup.web.interrupted")}</Alert>;
        case "failed":
            return <Alert tone="danger" title={t("admin:backup.web.failedTitle")}>{job.no_space ? t("admin:backup.web.noSpace") : job.error}</Alert>;
    }
}
