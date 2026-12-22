import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BellRing, Pencil, Plus, Trash2 } from "lucide-react";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import ConfirmDialog from "@/components/ConfirmDialog";
import DataTable, { type CompleteColumn } from "@/components/DataTable";
import Mono from "@/components/Mono";
import { PageBody } from "@/components/PageShell";
import RelativeTime from "@/components/RelativeTime";
import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useCurrentProject } from "@/layout/ProjectShell";
import { alertsHref } from "@/layout/nav";
import { type AlertRule, deleteAlertRule, listAlertRules, updateAlertRule } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { severityTone } from "@/lib/severity";
import { formatSeconds } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import { FIXED_TABLE } from "@/lib/useTableState";

import AlertRuleDialog from "./AlertRuleDialog";
import { kindOf, severityOfFinding } from "./kinds";

// What is open over the page; a rule of null is a new one.
type Dialog = { do: "edit"; rule: AlertRule | null } | { do: "turn off" | "delete"; rule: AlertRule };

// AlertRulesPage is what opens alerts and how fresh the data behind it
// is. Admins add, change and delete rules, and turn them on and off.
export default function AlertRulesPage() {
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const mayChange = access.can("alerts:manage");
    const { data, error, refetch } = useQuery({
        queryKey: qk.alertRules(project.id),
        queryFn: () => listAlertRules(project.id),
    });
    const [dialog, setDialog] = useState<Dialog | null>(null);
    const { reload, turn, remove } = useRuleActions(project.id);
    const turnOn = turn.mutate;
    const columns = useMemo(
        () =>
            ruleColumns(project.slug, mayChange, (rule, on) => (on ? turnOn({ rule, on }) : setDialog({ do: "turn off", rule })), setDialog),
        [project.slug, mayChange, turnOn],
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
                            Add rule
                        </Button>
                    )
                }
                empty={
                    <StateView
                        state="empty"
                        icon={<BellRing />}
                        title="No rules you may see"
                        description="Your role does not give access to the data these rules watch."
                    />
                }
            />
            {access.known && !mayChange && <p className="text-xs text-text-muted">{access.need("alerts:manage")}.</p>}
            {dialog?.do === "edit" && (
                <AlertRuleDialog projectID={project.id} rule={dialog.rule} onClose={() => setDialog(null)} onSaved={reload} />
            )}
            <ConfirmDialog
                open={dialog?.do === "turn off"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={`Turn off “${dialog?.rule?.name}”?`}
                description="Its open alerts are resolved. What happens while it is off opens no alert later, even if you turn it on again."
                confirmLabel="Turn off"
                destructive
                onConfirm={() => dialog?.rule && turn.mutateAsync({ rule: dialog.rule, on: false })}
            />
            <ConfirmDialog
                open={dialog?.do === "delete"}
                onOpenChange={(open) => !open && setDialog(null)}
                title={`Delete “${dialog?.rule?.name}”?`}
                description="Its open alerts are resolved. The alerts it has opened stay in the list."
                confirmLabel="Delete rule"
                destructive
                onConfirm={() => dialog?.rule && remove.mutateAsync(dialog.rule)}
            />
        </PageBody>
    );
}

// Freshness says how late an alert may be, and what never opens one.
function Freshness({ every }: { every: number }) {
    return (
        <Alert title="What to expect">
            <ul className="list-disc pl-4">
                <li>
                    {every > 0
                        ? `Logins and the SSH audit are collected every ${every === 3600 ? "hour" : formatSeconds(every)}, so an alert on them can be that late.`
                        : "Scheduled collection is off: logins and the SSH audit are only collected when an agent connects or someone asks."}{" "}
                    Autostart, containers, credential files, network security and Git repositories are collected less often, once a day by
                    default. A full security scan runs only when someone starts it.
                </li>
                <li>
                    A security finding is one per host and problem: a second container that runs privileged opens no further alert.
                </li>
                <li>The first result of a host is only a baseline: the keys and findings it came with open no alerts.</li>
                <li>
                    Checks that are new after an upgrade join the baseline too. What they find the first time is under Security but
                    opens no alert.
                </li>
            </ul>
        </Alert>
    );
}

function useRuleActions(projectID: string) {
    const client = useQueryClient();
    const reload = () => client.invalidateQueries({ queryKey: qk.alerts(projectID) });
    const turn = useMutation({
        mutationFn: ({ rule, on }: { rule: AlertRule; on: boolean }) => updateAlertRule(projectID, rule.id, { enabled: on }),
        onSuccess: (_, { rule, on }) =>
            toast.success(on ? `“${rule.name}” is on, for what happens from now on` : `“${rule.name}” is off`),
        // The dialog shows its own error.
        onError: (e, { on }) => on && toast.error(`Could not turn it on: ${humanizeError(e)}`),
        onSettled: reload,
    });
    const remove = useMutation({
        mutationFn: (rule: AlertRule) => deleteAlertRule(projectID, rule.id),
        onSuccess: (_, rule) => toast.success(`“${rule.name}” is deleted`),
        onSettled: reload,
    });
    return { reload, turn, remove };
}

const secondary = "text-text-secondary";

function ruleColumns(
    slug: string,
    mayChange: boolean,
    onChange: (rule: AlertRule, on: boolean) => void,
    open: (dialog: Dialog) => void,
): CompleteColumn<AlertRule>[] {
    return [
        {
            id: "name",
            header: "Rule",
            primary: true,
            className: "whitespace-normal",
            cell: (r) => (
                <span className="grid gap-0.5 py-1">
                    <span className="font-medium">{r.name}</span>
                    <span className="text-xs font-normal text-text-secondary">{kindOf(r.kind)?.when(r.params) ?? r.kind}</span>
                </span>
            ),
        },
        { id: "scope", header: "Hosts", phone: "left", className: secondary, cell: (r) => <Scope {...r.scope} /> },
        {
            id: "severity",
            header: "Severity",
            cell: (r) =>
                severityOfFinding(r.kind) ? (
                    <span className={secondary}>The finding’s</span>
                ) : (
                    <Badge tone={severityTone(r.severity)}>{r.severity}</Badge>
                ),
        },
        {
            id: "channels",
            header: "Sent to",
            phone: "below",
            className: `${secondary} whitespace-normal`,
            cell: (r) => r.channels.map((w) => w.name).join(", ") || "Not sent",
        },
        {
            id: "last_alert",
            header: "Last alert",
            phone: "right",
            className: secondary,
            cell: (r) =>
                r.last_alert_at_ms ? (
                    <Link to={alertsHref(slug, r.kind)} className="hover:underline">
                        <RelativeTime value={new Date(r.last_alert_at_ms)} />
                    </Link>
                ) : (
                    "Never"
                ),
        },
        {
            id: "enabled",
            header: "On",
            phone: "beside",
            cell: (r) => (
                <Switch
                    aria-label={r.name}
                    checked={r.enabled}
                    disabled={!mayChange}
                    onCheckedChange={(on) => onChange(r, on)}
                />
            ),
        },
        ...(mayChange
            ? [
                  {
                      id: "actions",
                      header: "Actions",
                      actions: true,
                      phone: "below" as const,
                      cell: (r: AlertRule) => (
                          <span className="flex justify-end gap-1">
                              <Button size="sm" variant="ghost" aria-label={`Edit ${r.name}`} onClick={() => open({ do: "edit", rule: r })}>
                                  <Pencil />
                              </Button>
                              {!r.builtin && (
                                  <Button size="sm" variant="ghost" aria-label={`Delete ${r.name}`} onClick={() => open({ do: "delete", rule: r })}>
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

function Scope({ tag, not_tag }: AlertRule["scope"]) {
    if (!tag && !not_tag) return "All hosts";
    return (
        <>
            {tag ? <Mono>{tag}</Mono> : "All"}
            {not_tag && (
                <>
                    {" "}
                    except <Mono>{not_tag}</Mono>
                </>
            )}
        </>
    );
}
