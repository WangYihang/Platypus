import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { approveHost, rejectHost } from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
import { qk } from "../../lib/queryKeys";
import { t } from "@/i18n";

// useApprovalMutations approves and rejects pending hosts, and reloads
// everything that shows them. RejectButton's dialog shows why a rejection
// failed.
export function useApprovalMutations(projectID: string) {
    const qc = useQueryClient();

    function invalidate() {
        void qc.invalidateQueries({ queryKey: qk.hosts(projectID) });
        void qc.invalidateQueries({ queryKey: qk.pendingHosts(projectID) });
        void qc.invalidateQueries({ queryKey: qk.pendingHostsCount(projectID) });
        void qc.invalidateQueries({ queryKey: ["host", projectID] });
    }

    const approveMu = useMutation({
        mutationFn: ({ hid, reason }: { hid: string; reason: string; kept?: boolean }) =>
            approveHost(projectID, hid, reason),
        onSuccess: (_, { kept }) => {
            toast.success(t(kept ? "hosts:reinstalled.kept" : "hosts:approve.done"));
            invalidate();
        },
        onError: (e) => toast.error(humanizeError(e)),
    });

    const rejectMu = useMutation({
        mutationFn: ({ hid, reason }: { hid: string; reason: string }) =>
            rejectHost(projectID, hid, reason),
        onSuccess: () => {
            toast.success(t("hosts:reject.done"));
            invalidate();
        },
    });

    return { approveMu, rejectMu };
}
