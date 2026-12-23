import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router-dom";

import InlineError from "@/components/InlineError";
import { Alert, type AlertTone } from "@/components/ui/alert";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { type BulkTask, getBulkTaskHost, startConnectionCheck } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { useBulkTask } from "@/lib/queries/bulkTasks";
import { qk } from "@/lib/queryKeys";
import ConnectionFields, { NO_CONNECTION, connectionOf } from "@/pages/fleet/bulk/ConnectionFields";
import ConnectionResult from "@/pages/tasks/ConnectionResult";
import { hostSentence } from "@/pages/tasks/tasks";

import { HostActionButton, useHostContext } from "./HostContext";
import type { PluginUIProps } from "./plugins/registry";

/** Can this host connect to an address and port (#606)? */
export default function ReachabilityView({ projectID, agentID }: PluginUIProps) {
    const t = useT();
    const project = useCurrentProject();
    const [input, setInput] = useState(NO_CONNECTION);
    const connection = connectionOf(input);
    const start = useMutation({ mutationFn: () => startConnectionCheck(projectID, { agent_ids: [agentID], ...connection! }) });
    return (
        <div className="grid max-w-180 gap-5">
            <p className="text-sm text-text-secondary">{t("tasks:reach.what")}</p>
            <form
                className="grid gap-4"
                onSubmit={(e) => {
                    e.preventDefault();
                    if (connection) start.mutate();
                }}
            >
                <ConnectionFields value={input} onChange={setInput} />
                <HostActionButton needs="hosts:exec" size="sm" type="submit" className="w-fit" disabled={!connection} loading={start.isPending}>
                    {t("tasks:reach.submit")}
                </HostActionButton>
            </form>
            <InlineError error={start.error} what={t("tasks:reach.failed")} />
            {start.data && <Answer key={start.data.id} projectID={projectID} started={start.data} />}
            <p className="text-xs text-text-muted">
                <Trans
                    k="tasks:reach.recorded"
                    parts={{ link: <Link className="underline underline-offset-2" to={`${projectHref(project.slug, "activity/tasks")}?kind=connect_check`} /> }}
                />
            </p>
        </div>
    );
}

function Answer({ projectID, started }: { projectID: string; started: BulkTask }) {
    const t = useT();
    const { host } = useHostContext();
    const task = useBulkTask(projectID, started.id).data ?? started;
    const done = task.state === "finished";
    const { data: answer, error, refetch } = useQuery({
        queryKey: qk.bulkTaskHost(projectID, task.id, 0, task.state),
        queryFn: () => getBulkTaskHost(projectID, task.id, 0),
        enabled: done,
    });
    const target = task.title;
    if (!answer) {
        return error ? <InlineError error={error} what={t("tasks:result")} onRetry={refetch} /> : <Alert tone="info">{t("tasks:reach.running", { target })}</Alert>;
    }
    const [tone, title]: [AlertTone, string] =
        answer.state === "succeeded"
            ? ["success", t("tasks:reach.yes", { host: hostName(host), target })]
            : answer.connection
              ? ["danger", t("tasks:reach.no", { host: hostName(host), target })]
              : ["warning", t("tasks:reach.unsure", { target })];
    return (
        <div className="grid gap-4" data-testid="reachability-answer">
            <Alert tone={tone} title={title}>
                {hostSentence("connect_check", answer)}
            </Alert>
            {answer.connection && <ConnectionResult check={answer.connection} />}
        </div>
    );
}
