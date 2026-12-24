import type { FilterLook, FilterValues, ServerColumn } from "@/components/DataTable";
import HostLink from "@/components/HostLink";
import RelativeTime from "@/components/RelativeTime";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { Tone } from "@/layout/theme";
import type { Alert, AlertState } from "@/lib/api";
import { written } from "@/lib/nouns";
import { ruleName, sentences } from "@/lib/sentence";
import { severityLabel, severityOptions, severityTone } from "@/lib/severity";

import { alertKindOptions, kindOf } from "./kinds";
import { MutedBadge } from "./mutes/MutedNow";
import { type T } from "@/i18n";

export const ALERT_FILTERS = ["state", "severity", "kind", "host_id"] as const;

const STATES: Record<AlertState, Tone> = { open: "warning", acknowledged: "neutral", resolved: "neutral" };

const secondary = "text-text-secondary";


/** The columns of the alerts; act is there for who may. */
export const alertColumns = (
    t: T,
    slug: string,
    host: FilterLook & FilterValues,
    act?: { acknowledge: (alert: Alert) => void; mute: (alert: Alert) => void },
): ServerColumn<Alert>[] => [
    {
        id: "severity",
        header: t("alerts:column.severity"),
        phone: "beside",
        cell: (a) => <Badge tone={severityTone(a.severity)}>{severityLabel(a.severity)}</Badge>,
        filter: { options: severityOptions() },
    },
    {
        id: "title",
        header: t("alerts:column.alert"),
        primary: true,
        className: "whitespace-normal",
        cell: (a) => <span className="font-medium break-words">{sentences(a.title, a.texts?.title)}</span>,
    },
    {
        id: "host_id",
        header: t("alerts:column.host"),
        phone: "left",
        cell: (a) => (a.host_id ? <HostLink project={slug} id={a.host_id} name={a.hostname} view={kindOf(a.kind)?.view} /> : "—"),
        filter: host,
    },
    {
        id: "kind",
        header: t("alerts:column.rule"),
        className: secondary,
        cell: (a) => ruleName(a.kind, a.rule_name, a.default_name),
        filter: { options: alertKindOptions() },
    },
    {
        id: "count",
        header: t("alerts:column.times"),
        className: `${secondary} tabular-nums`,
        cell: (a) => written(a.count),
    },
    {
        id: "last_seen",
        header: t("alerts:column.lastSeen"),
        phone: "right",
        className: secondary,
        cell: (a) => <RelativeTime value={new Date(a.last_seen_at_ms)} />,
    },
    {
        id: "state",
        header: t("alerts:column.state"),
        cell: (a) => (
            <span className="inline-flex flex-wrap items-center gap-1.5">
                <Badge tone={STATES[a.state]}>{t(`alerts:state.${a.state}`)}</Badge>
                <MutedBadge until={a.muted_until_ms} />
            </span>
        ),
        filter: { options: (Object.keys(STATES) as AlertState[]).map((value) => ({ value, label: t(`alerts:state.${value}`) })) },
    },
    ...(act
        ? [
              {
                  id: "actions",
                  header: t("alerts:column.actions"),
                  actions: true,
                  phone: "below" as const,
                  cell: (a: Alert) =>
                      a.state !== "resolved" && (
                          <span className="flex justify-end gap-1.5 max-md:justify-start">
                              {a.state === "open" && (
                                  <Button size="sm" variant="outline" onClick={() => act.acknowledge(a)}>
                                      {t("alerts:acknowledge.do")}
                                  </Button>
                              )}
                              <Button size="sm" variant="outline" onClick={() => act.mute(a)}>
                                  {t("alerts:mute.open")}
                              </Button>
                          </span>
                      ),
              },
          ]
        : []),
];
