import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { type BulkTask, listAllBulkTaskHosts, removeSSHKeys } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import { lacksAdmin } from "./sshKeys";
import { outcomeStates } from "./tasks";
import { useT } from "@/i18n";

const WAITING = outcomeStates(["needs_approval"]);

// LastWayIn names the hosts that kept a key because nobody could sign in by
// SSH without it, and removes it there too when somebody says so.
export default function LastWayIn({ projectID, task, onStarted }: { projectID: string; task: BulkTask; onStarted: (next: BulkTask) => void }) {
    const t = useT();
    const [asking, setAsking] = useState(false);
    const { data: hosts, error, refetch } = useQuery({
        queryKey: qk.bulkTaskHosts(projectID, task.id, WAITING),
        queryFn: () => listAllBulkTaskHosts(projectID, task.id, WAITING),
    });
    if (error) return <InlineError error={error} what={t("tasks:keys.lastWayIn.notLoaded")} onRetry={refetch} />;
    if (!hosts?.length) return null;
    const count = hosts.length;
    const named = (noAdmin: boolean) => hosts.filter((h) => lacksAdmin(h) === noAdmin).map((h) => h.hostname || h.agent_id).join(", ");
    const [nobody, noAdmin] = [named(false), named(true)];
    return (
        <Alert tone="warning" title={t("tasks:keys.lastWayIn.title", { count })}>
            <div className="grid justify-items-start gap-2">
                {nobody && <span className="wrap-anywhere">{t("tasks:keys.lastWayIn.why", { names: nobody })}</span>}
                {noAdmin && <span className="wrap-anywhere">{t("tasks:keys.lastWayIn.whyNoAdmin", { names: noAdmin })}</span>}
                <Button size="sm" variant="outline" onClick={() => setAsking(true)}>
                    {t("tasks:keys.lastWayIn.open")}
                </Button>
            </div>
            <ConfirmDialog
                open={asking}
                onOpenChange={setAsking}
                title={t("tasks:keys.lastWayIn.ask", { count })}
                description={[
                    nobody && t("tasks:keys.lastWayIn.means", { names: nobody }),
                    noAdmin && t("tasks:keys.lastWayIn.meansNoAdmin", { names: noAdmin }),
                ].filter(Boolean).join(t("common:space"))}
                confirmLabel={t("tasks:keys.lastWayIn.confirm", { count })}
                destructive
                onConfirm={async () => {
                    onStarted(
                        await removeSSHKeys(projectID, {
                            agent_ids: hosts.map((h) => h.agent_id),
                            fingerprints: task.request?.fingerprints ?? [],
                            last_way_in: true,
                        }),
                    );
                }}
            />
        </Alert>
    );
}
