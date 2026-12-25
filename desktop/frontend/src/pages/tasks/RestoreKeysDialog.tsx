import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import FormDialog from "@/components/FormDialog";
import StateView from "@/components/StateView";
import { type BulkTask, listAllBulkTaskHosts, restoreSSHKeys } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";

import { restorable } from "./sshKeys";
import { useT } from "@/i18n";

/** Puts back the files with keys that a task replaced. */
export default function RestoreKeysDialog({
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
        queryFn: async () => (await listAllBulkTaskHosts(projectID, task.id, [])).filter((h) => restorable(h).length > 0),
    });
    const n = hosts?.length ?? 0;
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t("tasks:keys.restore.title", { count: n })}
            description={t(task.kind === "ssh_key_add" ? "tasks:keys.restore.afterAdd" : "tasks:keys.restore.afterRemove")}
            submitLabel={t("tasks:keys.restore.submit", { count: n })}
            submitDisabled={n === 0 || !countTyped(n, typed)}
            destructive
            onSubmit={async () => onStarted(await restoreSSHKeys(projectID, task.id))}
            data-testid="restore-keys-dialog"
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
