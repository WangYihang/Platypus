import { useMutation, useQueryClient } from "@tanstack/react-query";

import { Alert } from "@/components/ui/alert";
import StateSign from "@/components/StateSign";
import { type JobsOf, useResumableJobs } from "@/components/useResumableJobs";
import { ApiError } from "@/lib/apiError";
import type { ResumableJob } from "@/lib/api/resumable_jobs";
import { useHostContext } from "./HostContext";
import AgentUpgradeNotice from "./plugins/shared/AgentUpgradeNotice";
import { agentPlatform } from "./useLatestAgent";
import InlineError from "@/components/InlineError";
import { qk } from "@/lib/queryKeys";
import { fromNow } from "@/lib/time";
import { useT } from "@/i18n";

/** A scan of the host that runs on the server as a job, whoever started it. `parts` is the
 *  field of its request that names the checks to run, and `only` are those, if it is not
 *  for all. */
export function useScan<Opts>(of: JobsOf, parts: string, start: (opts: Opts) => Promise<ResumableJob>, onDone: () => void) {
    const queryClient = useQueryClient();
    const { jobs, running } = useResumableJobs(of, onDone);
    const started = useMutation({
        mutationFn: (opts: Opts) =>
            start(opts).catch((e: unknown) => {
                // Somebody else was faster: the list shows theirs.
                if (!(e instanceof ApiError && e.code === "already_running")) throw e;
            }),
        onSuccess: () => queryClient.invalidateQueries({ queryKey: qk.resumableJobs(of.projectID, of.agentID, of.pluginID, of.method) }),
    });
    const failed = jobs[0]?.state === "failed" ? new Error(jobs[0].error) : null;
    return {
        of,
        start: started.mutate,
        busy: started.isPending || !!running,
        running,
        only: new Set((running?.request as Record<string, string[] | undefined> | undefined)?.[parts]),
        error: started.error ?? (started.isPending ? null : failed),
    };
}

/** Why the scan did not run; an agent that is too old for it is offered the upgrade. */
export function ScanError({ error, what, feature, of }: { error: unknown; what: string; feature: string; of: JobsOf }) {
    const t = useT();
    const { host } = useHostContext();
    if (!(error instanceof ApiError && error.code === "needs_agent_upgrade")) return <InlineError error={error} what={what} />;
    return (
        <AgentUpgradeNotice
            feature={feature}
            pluginID={of.pluginID}
            projectID={of.projectID}
            hostID={host?.id ?? ""}
            agentID={of.agentID}
            agentVersion={host?.build_version}
            platform={agentPlatform(host)}
            advice={t("host:scan.tooOld")}
        />
    );
}

/** Says that a scan runs, since when, and that one need not wait for it. */
export function ScanRunning({ job }: { job?: ResumableJob }) {
    const t = useT();
    if (!job) return null;
    return (
        <Alert tone="info" icon={<StateSign state="running" />} data-testid="scan-running">
            {t(job.state === "waiting" ? "host:scan.waiting" : "host:scan.running", { time: fromNow(new Date(job.created_at_ms)) })}
        </Alert>
    );
}
