
import { palette, space } from "../../../layout/theme";
import { Host } from "../../../lib/api";

import { ApproveButton, RejectButton } from "./HostConflict";

interface Props {
    host: Host;
    approving: boolean;
    rejecting: boolean;
    onApprove: () => void;
    onReject: () => unknown;
}

// ApprovalActions is the inline Approve / Reject button pair that
// renders inside a HostCard when `host.approval_status === "pending"`.
// Approve fires straight through (worst case = revoke later).
// RejectButton asks first, because it forces a re-enroll. A host whose agent claims another host's
// identity (conflict_host_id) asks first: approve as a new host, or
// replace the other host (ApproveButton).
export default function ApprovalActions({
    host,
    approving,
    rejecting,
    onApprove,
    onReject,
}: Props) {
    return (
        <div
            data-testid="host-card-approval-actions"
            onClick={(e) => {
                // The HostCard wrapper is itself clickable — stop the
                // click so approving doesn't also navigate into the
                // host detail view.
                e.stopPropagation();
            }}
            style={{
                display: "flex",
                gap: space[2],
                marginTop: space[2],
                paddingTop: space[2],
                borderTop: `1px dashed ${palette.warning}`,
            }}
        >
            <ApproveButton
                host={host}
                disabled={approving || rejecting}
                approving={approving}
                onApprove={onApprove}
                data-testid="host-card-approve"
                style={{ flex: 1 }}
            />
            <RejectButton
                host={host}
                disabled={approving}
                rejecting={rejecting}
                onReject={onReject}
                data-testid="host-card-reject"
                style={{ flex: 1 }}
            />
        </div>
    );
}
