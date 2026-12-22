import type { FilterLook, FilterValues, ServerColumn } from "@/components/DataTable";
import HostLink from "@/components/HostLink";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { Tone } from "@/layout/theme";
import type { Alert, AlertState } from "@/lib/api";
import { severityTone } from "@/lib/severity";

import { ALERT_KINDS, kindOf } from "./kinds";

export const ALERT_FILTERS = ["state", "severity", "kind", "host_id"] as const;

const STATES: Record<AlertState, { label: string; tone: Tone }> = {
    open: { label: "Open", tone: "warning" },
    acknowledged: { label: "Acknowledged", tone: "neutral" },
    resolved: { label: "Resolved", tone: "neutral" },
};
const SEVERITIES = ["critical", "high", "medium", "low", "info"];

const secondary = "text-text-secondary";
const options = (all: Record<string, { label: string }>) =>
    Object.entries(all).map(([value, { label }]) => ({ value, label }));

/** The columns of the alerts; onAcknowledge is there for who may. */
export const alertColumns = (
    slug: string,
    host: FilterLook & FilterValues,
    onAcknowledge?: (alert: Alert) => void,
): ServerColumn<Alert>[] => [
    {
        id: "severity",
        header: "Severity",
        phone: "beside",
        cell: (a) => <Badge tone={severityTone(a.severity)}>{a.severity}</Badge>,
        filter: { options: SEVERITIES.map((value) => ({ value })) },
    },
    {
        id: "title",
        header: "Alert",
        primary: true,
        className: "whitespace-normal",
        cell: (a) => <span className="font-medium break-words">{a.title}</span>,
    },
    {
        id: "host_id",
        header: "Host",
        phone: "left",
        cell: (a) => <HostLink project={slug} id={a.host_id} name={a.hostname} view={kindOf(a.kind)?.view} />,
        filter: host,
    },
    {
        id: "kind",
        header: "Rule",
        className: secondary,
        cell: (a) => a.rule_name,
        filter: { options: options(ALERT_KINDS) },
    },
    {
        id: "count",
        header: "Times",
        className: `${secondary} tabular-nums`,
        cell: (a) => a.count.toLocaleString("en-US"),
    },
    {
        id: "last_seen",
        header: "Last seen",
        phone: "right",
        className: secondary,
        cell: (a) => <RelativeTime value={new Date(a.last_seen_at_ms)} />,
    },
    {
        id: "state",
        header: "State",
        cell: (a) => <Badge tone={STATES[a.state].tone}>{STATES[a.state].label}</Badge>,
        filter: { options: options(STATES) },
    },
    ...(onAcknowledge
        ? [
              {
                  id: "actions",
                  header: "Actions",
                  actions: true,
                  phone: "below" as const,
                  cell: (a: Alert) =>
                      a.state === "open" && (
                          <Button size="sm" variant="outline" onClick={() => onAcknowledge(a)}>
                              Acknowledge
                          </Button>
                      ),
              },
          ]
        : []),
];
