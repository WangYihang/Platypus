import type { BulkInstallRow, ScopeApproval } from "@/lib/api/agents/plugins";
import ApproveScopeChange from "@/pages/host/plugins/ApproveScopeChange";

import { approvalGroups } from "./bulkTargets";

// ScopeApprovalGroups follows a bulk install or upgrade whose hosts
// reported needs_approval (#475): one review per distinct change (the
// hosts that share its digest), each approved on its own and sent
// again to those hosts only, with that digest.
export default function ScopeApprovalGroups({
    rows,
    names,
    verb,
    busy,
    onApprove,
}: {
    rows: readonly BulkInstallRow[];
    names: ReadonlyMap<string, string>;
    /** "install" or "upgrade". */
    verb: string;
    busy: boolean;
    onApprove: (approve: ScopeApproval, agentIDs: string[]) => void;
}) {
    const groups = approvalGroups(rows);
    if (groups.length === 0) return null;
    return (
        <section data-testid="scope-approval-groups" className="flex flex-col gap-3">
            <h3 className="text-sm font-medium">
                {groups.length === 1 ? "One change needs" : `${groups.length} different changes need`} your approval
            </h3>
            {groups.map((g) => (
                <div
                    key={g.change.digest}
                    data-testid={`scope-approval-group-${g.change.digest.slice(0, 12)}`}
                    className="flex flex-col gap-2 rounded-md border border-border p-3"
                >
                    <div className="text-xs text-text-secondary">
                        {g.agentIDs.length === 1 ? "1 host" : `${g.agentIDs.length} hosts`}:{" "}
                        {g.agentIDs.map((id) => names.get(id) ?? id).join(", ")}
                    </div>
                    <ApproveScopeChange
                        change={g.change}
                        needsApproval
                        busy={busy}
                        action={`Approve and ${verb} ${g.agentIDs.length === 1 ? "1 host" : `${g.agentIDs.length} hosts`}`}
                        onGo={(approve) => approve && onApprove(approve, g.agentIDs)}
                    />
                </div>
            ))}
        </section>
    );
}
