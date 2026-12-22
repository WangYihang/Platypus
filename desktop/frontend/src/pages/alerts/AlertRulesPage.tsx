import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BellRing } from "lucide-react";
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
import { Switch } from "@/components/ui/switch";
import { useCurrentProject } from "@/layout/ProjectShell";
import { alertsHref } from "@/layout/nav";
import { type AlertRule, listAlertRules, setAlertRuleEnabled } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { hasRole } from "@/lib/roles";
import { severityTone } from "@/lib/severity";
import { formatSeconds } from "@/lib/time";
import { useProjectRole } from "@/lib/useProjectRole";
import { FIXED_TABLE } from "@/lib/useTableState";

import { kindOf } from "./kinds";

// AlertRulesPage is what opens alerts, how fresh the data behind it is,
// and a switch for each rule.
export default function AlertRulesPage() {
    const project = useCurrentProject();
    const mayChange = hasRole(useProjectRole(project.id), "admin");
    const { data, error, refetch } = useQuery({
        queryKey: qk.alertRules(project.id),
        queryFn: () => listAlertRules(project.id),
    });
    const [turningOff, setTurningOff] = useState<AlertRule | null>(null);
    const change = useChange(project.id);
    const turnOn = change.mutate;
    const columns = useMemo(
        () =>
            ruleColumns(project.slug, mayChange, (rule, on) => (on ? turnOn({ rule, on }) : setTurningOff(rule))),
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
                empty={
                    <StateView
                        state="empty"
                        icon={<BellRing />}
                        title="No rules you may see"
                        description="Your role does not give access to the data these rules watch."
                    />
                }
            />
            {!mayChange && <p className="text-xs text-text-muted">Only an admin can turn rules on or off.</p>}
            <ConfirmDialog
                open={turningOff !== null}
                onOpenChange={(open) => !open && setTurningOff(null)}
                title={`Turn off “${turningOff?.name}”?`}
                description="Its open alerts are resolved. What happens while it is off opens no alert later, even if you turn it on again."
                confirmLabel="Turn off"
                destructive
                onConfirm={() => turningOff && change.mutateAsync({ rule: turningOff, on: false })}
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
                    A full security scan runs only when someone starts it.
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

function useChange(projectID: string) {
    const client = useQueryClient();
    return useMutation({
        mutationFn: ({ rule, on }: { rule: AlertRule; on: boolean }) => setAlertRuleEnabled(projectID, rule.id, on),
        onSuccess: (_, { rule, on }) =>
            toast.success(on ? `“${rule.name}” is on, for what happens from now on` : `“${rule.name}” is off`),
        // The dialog shows its own error.
        onError: (e, { on }) => on && toast.error(`Could not turn it on: ${humanizeError(e)}`),
        onSettled: () => client.invalidateQueries({ queryKey: qk.alerts(projectID) }),
    });
}

const secondary = "text-text-secondary";

function ruleColumns(
    slug: string,
    mayChange: boolean,
    onChange: (rule: AlertRule, on: boolean) => void,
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
                r.kind === "finding_new" ? (
                    <span className={secondary}>The finding’s</span>
                ) : (
                    <Badge tone={severityTone(r.severity)}>{r.severity}</Badge>
                ),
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
