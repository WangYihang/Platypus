import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { BellRing, CircleCheck } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import DataTable from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { projectHref } from "@/layout/nav";
import { type Alert, acknowledgeAlerts, listAlerts } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useHostFilter } from "@/lib/queries/hosts";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { type TableState, useTableState } from "@/lib/useTableState";

import AlertDetail from "./AlertDetail";
import FailingChannels from "./FailingChannels";
import { ALERT_FILTERS, alertColumns } from "./alertColumns";
import { MuteDialog } from "./mutes/later";
import { MutedNow } from "./mutes/MutedNow";
import { useT } from "@/i18n";

// AlertsPage is every alert of the project, the last seen first. The tab
// opens it on the open ones.
export default function AlertsPage() {
    const t = useT();
    const project = useCurrentProject();
    const state = useTableState(ALERT_FILTERS);
    const { filters } = state;
    const host = useHostFilter(project.id, filters.host_id);
    const mayAcknowledge = useAccess(project.id).can("alerts:ack");
    const [muting, setMuting] = useState<Alert | null>(null);
    const { acknowledge, busy, done } = useAcknowledge(project.id);
    const columns = useMemo(
        () => alertColumns(t, project.slug, host, mayAcknowledge ? { acknowledge: (a) => acknowledge([a]), mute: setMuting } : undefined),
        [t, project.slug, host, mayAcknowledge, acknowledge],
    );
    const query = { state: filters.state, severity: filters.severity, kind: filters.kind, host_id: filters.host_id[0] };
    const page = usePagedList(qk.alertPages(project.id, query), (cursor) => listAlerts(project.id, query, cursor), {
        keepPrevious: true,
    });
    return (
        <PageBody>
            <FailingChannels />
            <MutedNow />
            <DataTable<Alert>
                // A new table after acknowledging: what was selected is done.
                key={`${project.id} ${done}`}
                mode="server"
                id="alerts"
                noun="alert"
                state={state}
                columns={columns}
                page={page}
                rowID={(a) => a.id}
                detail={(a) => <AlertDetail alert={a} slug={project.slug} />}
                selection={
                    mayAcknowledge
                        ? {
                              label: (a) => t("alerts:list.row", { title: a.title, host: a.hostname }),
                              actions: (rows) => {
                                  const open = rows.filter((a) => a.state === "open");
                                  return (
                                      <Button size="sm" disabled={open.length === 0} loading={busy} onClick={() => acknowledge(open)}>
                                          {open.length === rows.length ? t("alerts:acknowledge.do") : t("alerts:acknowledge.doOpen", { n: open.length })}
                                      </Button>
                                  );
                              },
                          }
                        : undefined
                }
                empty={
                    <StateView
                        state="empty"
                        icon={<BellRing />}
                        title={t("alerts:list.none")}
                        description={t("alerts:list.noneWhy")}
                        action={<RulesLink slug={project.slug} />}
                    />
                }
                noMatch={
                    onlyOpen(state) && (
                        <StateView
                            state="empty"
                            icon={<CircleCheck />}
                            title={t("alerts:list.noneOpen")}
                            description={t("alerts:list.noneOpenWhy")}
                            action={
                                <div className="flex gap-2">
                                    <Button size="sm" variant="outline" onClick={state.clear}>
                                        {t("alerts:list.showPast")}
                                    </Button>
                                    <RulesLink slug={project.slug} />
                                </div>
                            }
                        />
                    )
                }
            />
            {muting && (
                <MuteDialog projectID={project.id} hostID={muting.host_id} ruleID={muting.rule_id} onClose={() => setMuting(null)} />
            )}
        </PageBody>
    );
}

const onlyOpen = ({ filters }: Pick<TableState, "filters">) =>
    Object.entries(filters).every(([id, on]) => (id === "state" ? on.join() === "open" : on.length === 0));

function RulesLink({ slug }: { slug: string }) {
    const t = useT();
    return (
        <Button asChild size="sm" variant="ghost">
            <Link to={projectHref(slug, "alerts/rules")}>{t("alerts:list.rules")}</Link>
        </Button>
    );
}

// useAcknowledge acknowledges alerts and has what shows them read again.
// done counts how often it did.
function useAcknowledge(projectID: string) {
    const t = useT();
    const client = useQueryClient();
    const [done, setDone] = useState(0);
    const { mutate, isPending } = useMutation({
        mutationFn: (alerts: readonly Alert[]) => acknowledgeAlerts(projectID, alerts.map((a) => a.id)),
        onSuccess: (n) => {
            setDone((d) => d + 1);
            toast.success(n > 0 ? t("alerts:acknowledge.done", { count: n }) : t("alerts:acknowledge.already"));
        },
        onError: (e) => toast.error(t("alerts:acknowledge.failed", { error: humanizeError(e) })),
        onSettled: () => client.invalidateQueries({ queryKey: qk.alerts(projectID) }),
    });
    return { acknowledge: mutate, busy: isPending, done };
}
