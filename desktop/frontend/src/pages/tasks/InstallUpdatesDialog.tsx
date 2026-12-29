import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import CheckboxLabel from "@/components/CheckboxLabel";
import FormDialog from "@/components/FormDialog";
import StateView from "@/components/StateView";
import { type BulkTask, installPackageUpdates, listAllBulkTaskHosts } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";

import { OthersAtWork } from "@/pages/host/work/later";
import { listWords } from "@/lib/listWords";

import { hasUpdates, isFix } from "./packageUpdates";
import { useT } from "@/i18n";

/** Installs what a check found, on every host where it found something. */
export default function InstallUpdatesDialog({
    projectID,
    check,
    onClose,
    onStarted,
}: {
    projectID: string;
    check: BulkTask;
    onClose: () => void;
    onStarted: (task: BulkTask) => void;
}) {
    const t = useT();
    const [restart, setRestart] = useState(false);
    const [typed, setTyped] = useState("");
    const { data: hosts, error, refetch } = useQuery({
        queryKey: qk.bulkTaskHosts(projectID, check.id, { updates: true }),
        queryFn: async () => (await listAllBulkTaskHosts(projectID, check.id, ["succeeded"])).filter(hasUpdates),
    });
    const n = hosts?.length ?? 0;
    const { packages, security_only: security } = check.request ?? {};
    const only = isFix(check) && !security && t("tasks:fix.how", { package: listWords(packages ?? []) });
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={isFix(check) ? t("tasks:title.installFix", { id: check.title }) : t("tasks:updates.install.title", { count: n })}
            description={[only, t("tasks:updates.install.how")].filter(Boolean).join(t("common:space"))}
            submitLabel={t("tasks:updates.install.submit", { count: n })}
            submitDisabled={n === 0 || !countTyped(n, typed)}
            destructive
            onSubmit={async (here) => {
                const task = await installPackageUpdates(projectID, { check_id: check.id, restart });
                if (here()) onStarted(task);
            }}
            data-testid="install-updates-dialog"
        >
            {!hosts ? (
                <StateView state="loading" what={t("tasks:updates.install.loading")} error={error} onRetry={refetch} />
            ) : n === 0 ? (
                <p className="text-sm">{t("tasks:updates.install.noneFound")}</p>
            ) : (
                <>
                    <p className="max-h-32 overflow-auto text-sm break-words">{hosts.map((h) => h.hostname || h.agent_id).join(", ")}</p>
                    <OthersAtWork projectID={projectID} hostIDs={hosts.map((h) => h.host_id)} />
                    <div>
                        <CheckboxLabel checked={restart} onChange={setRestart}>
                            <span className="text-text-primary">{t("tasks:updates.install.restart")}</span>
                        </CheckboxLabel>
                        <p className="pl-6 text-sm text-text-secondary">{t("tasks:updates.install.restartHint")}</p>
                    </div>
                    <TypedCount n={n} typed={typed} onChange={setTyped} />
                </>
            )}
        </FormDialog>
    );
}
