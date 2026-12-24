import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import {
    AgentUpgradeRequest,
    AgentUpgradeResponse,
    triggerAgentUpgrade,
} from "../../lib/api";
import { humanizeError } from "../../lib/humanizeError";
import { qk } from "../../lib/queryKeys";
import { t } from "@/i18n";

// The mutation behind the upgrade buttons, with its toasts. It invalidates the list and the
// host; the new version comes with a later poll of the host, once the agent is back.
//
// The route takes the agent's id, which is not that of the host; agentID defaults to hostID
// only for callers that know them equal.
export function useAgentUpgradeMutation(
    projectID: string,
    hostID: string,
    agentID: string = hostID,
) {
    const qc = useQueryClient();
    return useMutation<AgentUpgradeResponse, Error, AgentUpgradeRequest>({
        mutationFn: (body: AgentUpgradeRequest) =>
            triggerAgentUpgrade(projectID, agentID, body),
        // Status-code policy on the server: 200 / 202 for every case
        // where the upgrade flow actually ran, 5xx only when the
        // request never reached the agent. So onSuccess fires for
        // both "exited" (agent installing) and "failed" (agent
        // reported a problem) — both are useful operator feedback.
        // onError covers the genuine RPC errors (link drop, auth
        // expired, agent not connected → 404).
        onSuccess: (resp) => {
            if (resp.status === "exited") {
                toast.success(
                    resp.resolved_version
                        ? t("host:upgrade.installed", { version: resp.resolved_version })
                        : t("host:upgrade.installedNew"),
                );
            } else if (resp.status === "in_progress") {
                toast.info(t("host:upgrade.slow"));
            } else if (resp.status === "failed") {
                const code = resp.error_code || t("host:upgrade.unknownError");
                toast.error(
                    resp.error_message
                        ? t("host:upgrade.failedWhy", { code, why: resp.error_message })
                        : t("host:upgrade.failed", { code }),
                );
            } else {
                toast.warning(t("host:upgrade.unexpected", { status: resp.status }));
            }
            void qc.invalidateQueries({ queryKey: qk.hosts(projectID) });
            void qc.invalidateQueries({ queryKey: qk.host(projectID, hostID) });
            void qc.invalidateQueries({ queryKey: qk.agentUpgradeSummary(projectID) });
        },
        onError: (e) => toast.error(humanizeError(e)),
    });
}
