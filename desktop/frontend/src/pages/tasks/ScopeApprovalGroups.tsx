import { useMutation, useQuery } from "@tanstack/react-query";

import InlineError from "@/components/InlineError";
import { type BulkTask, listAllBulkTaskHosts, retryBulkTask } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import ApproveScopeChange from "@/pages/host/plugins/ApproveScopeChange";

import { approvalGroups, outcomeStates } from "./tasks";
import { useT } from "@/i18n";

const WAITING = outcomeStates(["needs_approval"]);

// ScopeApprovalGroups follows a plugin task with hosts that wait for an
// approval (#475): one review per distinct change (the hosts that share its
// digest). Approving one repeats the task on those hosts only, with that
// digest, as a new task.
export default function ScopeApprovalGroups({
    projectID,
    task,
    onRetried,
}: {
    projectID: string;
    task: BulkTask;
    onRetried: (next: BulkTask) => void;
}) {
    const t = useT();
    const waiting = useQuery({
        queryKey: qk.bulkTaskHosts(projectID, task.id, WAITING),
        queryFn: () => listAllBulkTaskHosts(projectID, task.id, WAITING),
    });
    const approve = useMutation({
        mutationFn: (digest: string) =>
            retryBulkTask(projectID, task.id, { states: WAITING, confirm_scope_change: true, scope_digest: digest }),
        onSuccess: onRetried,
    });
    const groups = approvalGroups(waiting.data ?? []);
    if (waiting.error) {
        return <InlineError error={waiting.error} what={t("tasks:approval.notLoaded")} onRetry={waiting.refetch} />;
    }
    if (groups.length === 0) return null;
    const action = task.kind === "plugin_install" ? "tasks:approval.install" : "tasks:approval.upgrade";
    return (
        <section data-testid="scope-approval-groups" className="flex flex-col gap-3">
            <h2 className="text-base font-semibold">
                {t("tasks:approval.title", { count: groups.length })}
            </h2>
            {groups.map((g) => (
                <div
                    key={g.change.digest}
                    data-testid={`scope-approval-group-${g.change.digest.slice(0, 12)}`}
                    className="flex flex-col gap-2 rounded-lg border border-border p-4"
                >
                    <div className="text-sm text-text-secondary">
                        {t("tasks:approval.hosts", { count: g.hosts.length, names: g.hosts.map((h) => h.hostname).join(", ") })}
                    </div>
                    <ApproveScopeChange
                        change={g.change}
                        needsApproval
                        busy={approve.isPending && approve.variables === g.change.digest}
                        disabled={approve.isPending}
                        action={t(action, { count: g.hosts.length })}
                        onGo={(a) => a && approve.mutate(a.digest)}
                    />
                </div>
            ))}
            <InlineError error={approve.error} />
        </section>
    );
}
