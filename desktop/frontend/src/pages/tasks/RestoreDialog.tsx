import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import FormDialog from "@/components/FormDialog";
import StateView from "@/components/StateView";
import { type BulkTask, listAllBulkTaskHosts, restoreBulkTask } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";

import { hasCopy } from "./restore";
import { useT } from "@/i18n";

const TEXTS = {
    ssh_key_add: { title: "tasks:keys.restore.title", what: "tasks:keys.restore.afterAdd" },
    ssh_key_remove: { title: "tasks:keys.restore.title", what: "tasks:keys.restore.afterRemove" },
    file_send: { title: "tasks:file.restore.title", what: "tasks:file.restore.what" },
} as const;

/** Puts back the files that a task replaced. */
export default function RestoreDialog({
    projectID,
    task,
    onClose,
    onStarted,
}: {
    projectID: string;
    task: BulkTask;
    onClose: () => void;
    onStarted: (next: BulkTask) => void;
}) {
    const t = useT();
    const [typed, setTyped] = useState("");
    const { data: hosts, error, refetch } = useQuery({
        queryKey: qk.bulkTaskHosts(projectID, task.id, { copies: true }),
        queryFn: async () => (await listAllBulkTaskHosts(projectID, task.id, [])).filter(hasCopy),
    });
    const n = hosts?.length ?? 0;
    const texts = TEXTS[task.kind as keyof typeof TEXTS];
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t(texts.title, { count: n })}
            description={t(texts.what)}
            submitLabel={t("tasks:keys.restore.submit", { count: n })}
            submitDisabled={n === 0 || !countTyped(n, typed)}
            destructive
            onSubmit={async (here) => {
                const next = await restoreBulkTask(projectID, task.id);
                if (here()) onStarted(next);
            }}
            data-testid="restore-dialog"
        >
            {!hosts ? (
                <StateView state="loading" what={t("tasks:keys.restore.loading")} error={error} onRetry={refetch} />
            ) : n === 0 ? (
                <p className="text-sm">{t("tasks:keys.restore.none")}</p>
            ) : (
                <>
                    <p className="max-h-32 overflow-auto text-sm break-words">{hosts.map((h) => h.hostname || h.agent_id).join(", ")}</p>
                    <TypedCount n={n} typed={typed} onChange={setTyped} />
                </>
            )}
        </FormDialog>
    );
}
