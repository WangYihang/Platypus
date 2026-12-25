import { useMemo, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { BellOff, BellRing, Pencil, Plus, Trash2 } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import { ScopeText } from "@/components/HostScope";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useCurrentProject } from "@/layout/ProjectShell";
import { alertsHref } from "@/layout/nav";
import { type AlertRule, deleteAlertRule, updateAlertRule } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useAlertRules } from "@/lib/queries/alerts";
import { qk } from "@/lib/queryKeys";
import { ruleName } from "@/lib/sentence";
import { severityLabel, severityTone } from "@/lib/severity";
import { formatSeconds } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import { FIXED_TABLE } from "@/lib/useTableState";

import AlertRuleDialog from "./AlertRuleDialog";
import { MuteDialog } from "./mutes/later";
import { kindOf, severityOfFinding } from "./kinds";
import { type T, useT } from "@/i18n";

// What is open over the page; a rule of null is a new one.
type Dialog = { do: "edit"; rule: AlertRule | null } | { do: "turn off" | "delete" | "mute"; rule: AlertRule };

// AlertRulesPage is what opens alerts and how fresh the data behind it
// is. Admins add, change and delete rules, and turn them on and off.
export default function AlertRulesPage() {
    const t = useT();
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const mayChange = access.can("alerts:manage");
    const mayMute = access.can("alerts:ack");
    const { data, error, refetch } = useAlertRules(project.id);
    const [dialog, setDialog] = useState<Dialog | null>(null);
    const { reload, turn, remove } = useRuleActions(project.id);
    const turnOn = turn.mutate;
    const name = dialog?.rule ? nameOfRule(dialog.rule) : "";
    const columns = useMemo(
        () =>
            ruleColumns(t, project.slug, { mayChange, mayMute }, (rule, on) => (on ? turnOn({ rule, on }) : setDialog({ do: "turn off", rule })), setDialog),
        [t, project.slug, mayChange, mayMute, turnOn],
    );
    return (
        <PageBody>
            {data && <Freshness every={data.collection_interval_sec} />}
            <DataTable<AlertRule>
                mode="complete"
                id="alert-rules"
                noun="rule"
                state={FIXED_TABLE}
                columns={columns}
                rows={data?.rules}
                error={error}
                refetch={refetch}
                rowID={(r) => r.id}
                toolbar={
                    mayChange && (
                        <Button size="sm" onClick={() => setDialog({ do: "edit", rule: null })}>
                            <Plus />
                            {t("alerts:rule.add")}
                        </Button>
                    )
                }
                empty={
                    <StateView
                        state="empty"
                        icon={<BellRing />}
                        title={t("alerts:rules.none")}
                        description={t("alerts:rules.noneWhy")}
                    />
                }
            />
            {access.known && !mayChange && <p className="text-xs text-text-muted">{access.need("alerts:manage")}{t("common:fullStop")}</p>}
            {dialog?.do === "edit" && (
                <AlertRuleDialog projectID={project.id} rule={dialog.rule} onClose={() => setDialog(null)} onSaved={reload} />
            )}
            {dialog?.do === "mute" && <MuteDialog projectID={project.id} ruleID={dialog.rule.id} onClose={() => setDialog(null)} />}
            <ConfirmDialog
                open={dialog?.do === "turn off"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={t("alerts:turnOff.title", { name })}
                description={t("alerts:turnOff.rule")}
                confirmLabel={t("alerts:turnOff.do")}
                destructive
                onConfirm={() => dialog?.rule && turn.mutateAsync({ rule: dialog.rule, on: false })}
            />
            <ConfirmDialog
                open={dialog?.do === "delete"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={t("alerts:delete.title", { name })}
                description={t("alerts:delete.rule")}
                confirmLabel={t("alerts:delete.doRule")}
                destructive
                onConfirm={() => dialog?.rule && remove.mutateAsync(dialog.rule)}
            />
        </PageBody>
    );
}

// Freshness says how late an alert may be, and what never opens one.
function Freshness({ every }: { every: number }) {
    const t = useT();
    return (
        <Alert title={t("alerts:freshness.title")}>
            <ul className="list-disc pl-4">
                <li>
                    {every === 3600
                        ? t("alerts:freshness.hourly")
                        : every > 0
                          ? t("alerts:freshness.every", { time: formatSeconds(every) })
                          : t("alerts:freshness.off")}
                    {t("common:space")}
                    {t("alerts:freshness.rest")}
                </li>
                <li>
                    {t("alerts:freshness.once")}
                </li>
                <li>{t("alerts:freshness.baseline")}</li>
                <li>
                    {t("alerts:freshness.newChecks")}
                </li>
            </ul>
        </Alert>
    );
}

function useRuleActions(projectID: string) {
    const t = useT();
    const client = useQueryClient();
    const reload = () => client.invalidateQueries({ queryKey: qk.alerts(projectID) });
    const turn = useMutation({
        mutationFn: ({ rule, on }: { rule: AlertRule; on: boolean }) => updateAlertRule(projectID, rule.id, { enabled: on }),
        onSuccess: (_, { rule, on }) =>
            toast.success(t(on ? "alerts:rules.isOn" : "alerts:isOff", { name: nameOfRule(rule) })),
        // The dialog shows its own error.
        onError: (e, { on }) => on && toast.error(t("alerts:turnOnFailed", { error: humanizeError(e) })),
        onSettled: reload,
    });
    const remove = useMutation({
        mutationFn: (rule: AlertRule) => deleteAlertRule(projectID, rule.id),
        onSuccess: (_, rule) => toast.success(t("alerts:delete.done", { name: nameOfRule(rule) })),
        onSettled: reload,
    });
    return { reload, turn, remove };
}

const nameOfRule = (r: AlertRule) => ruleName(r.kind, r.name, r.default_name);

const secondary = "text-text-secondary";

function ruleColumns(
    t: T,
    slug: string,
    { mayChange, mayMute }: { mayChange: boolean; mayMute: boolean },
    onChange: (rule: AlertRule, on: boolean) => void,
    open: (dialog: Dialog) => void,
): CompleteColumn<AlertRule>[] {
    return [
        {
            id: "name",
            header: t("alerts:column.rule"),
            primary: true,
            className: "whitespace-normal",
            cell: (r) => (
                <span className="grid gap-0.5 py-1">
                    <span className="font-medium">{nameOfRule(r)}</span>
                    <span className="text-xs font-normal text-text-secondary">{kindOf(r.kind)?.when(r.params) ?? r.kind}</span>
                </span>
            ),
        },
        { id: "scope", header: t("alerts:column.hosts"), phone: "left", className: secondary, cell: (r) => (kindOf(r.kind)?.noHost ? t("alerts:rule.noHosts") : <ScopeText {...r.scope} />) },
        {
            id: "severity",
            header: t("alerts:column.severity"),
            cell: (r) =>
                severityOfFinding(r.kind) ? (
                    <span className={secondary}>{t("alerts:rules.severityOfFinding")}</span>
                ) : (
                    <Badge tone={severityTone(r.severity)}>{severityLabel(r.severity!)}</Badge>
                ),
        },
        {
            id: "channels",
            header: t("alerts:column.sentTo"),
            phone: "below",
            className: `${secondary} whitespace-normal`,
            cell: (r) => r.channels.map((w) => w.name).join(t("common:listComma")) || <span className="whitespace-nowrap">{t("alerts:rules.notSent")}</span>,
        },
        {
            id: "last_alert",
            header: t("alerts:column.lastAlert"),
            phone: "right",
            className: secondary,
            cell: (r) =>
                r.last_alert_at_ms ? (
                    <Link to={alertsHref(slug, r.kind)} className="hover:underline">
                        <RelativeTime value={new Date(r.last_alert_at_ms)} />
                    </Link>
                ) : (
                    t("alerts:rules.never")
                ),
        },
        {
            id: "enabled",
            header: t("alerts:column.on"),
            phone: "beside",
            cell: (r) => (
                <Switch
                    aria-label={nameOfRule(r)}
                    checked={r.enabled}
                    disabled={!mayChange}
                    onCheckedChange={(on) => onChange(r, on)}
                />
            ),
        },
        ...(mayChange || mayMute
            ? [
                  {
                      id: "actions",
                      header: t("alerts:column.actions"),
                      actions: true,
                      phone: "below" as const,
                      cell: (r: AlertRule) => (
                          <span className="flex justify-end gap-1">
                              {mayMute && (
                                  <Button size="sm" variant="ghost" aria-label={t("alerts:mute.ruleNamed", { name: nameOfRule(r) })} title={t("alerts:mute.open")} onClick={() => open({ do: "mute", rule: r })}>
                                      <BellOff />
                                  </Button>
                              )}
                              {mayChange && (
                                  <Button size="sm" variant="ghost" aria-label={t("alerts:editNamed", { name: nameOfRule(r) })} onClick={() => open({ do: "edit", rule: r })}>
                                      <Pencil />
                                  </Button>
                              )}
                              {mayChange && !r.builtin && (
                                  <Button size="sm" variant="ghost" aria-label={t("alerts:delete.named", { name: nameOfRule(r) })} onClick={() => open({ do: "delete", rule: r })}>
                                      <Trash2 />
                                  </Button>
                              )}
                          </span>
                      ),
                  },
              ]
            : []),
    ];
}
