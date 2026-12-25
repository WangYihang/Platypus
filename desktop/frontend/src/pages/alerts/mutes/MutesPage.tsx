import { useMemo, useState } from "react";
import { BellOff, Plus } from "lucide-react";

import DataTable, { type ServerColumn } from "@/components/DataTable";
import { PageBody } from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import type { Tone } from "@/layout/theme";
import { type AlertMute, listAlertMutes } from "@/lib/api";
import { type MuteState, muteState } from "@/lib/mutes";
import { usePagedList } from "@/lib/queries/paged";
import { qk } from "@/lib/queryKeys";
import { formatSeconds } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";
import { FIXED_TABLE } from "@/lib/useTableState";
import { type T, useT } from "@/i18n";
import { personName } from "@/lib/personName";

import MuteActions from "./MuteActions";
import { MuteDialog } from "./later";
import { at, HostsOf, ruleOf, span, whoMade } from "./words";

const TONES: Record<MuteState, Tone> = { running: "warning", planned: "info", over: "neutral" };

const secondary = "text-text-secondary";

// MutesPage is what is muted, will be, and was in the last 90 days.
export default function MutesPage() {
    const t = useT();
    const project = useCurrentProject();
    const access = useAccess(project.id);
    const mayMute = access.can("alerts:ack");
    const [adding, setAdding] = useState(false);
    const columns = useMemo(() => muteColumns(t, mayMute), [t, mayMute]);
    const page = usePagedList(qk.alertMutes(project.id, {}), (cursor) => listAlertMutes(project.id, {}, cursor), {
        // No event says that one begins or ends by itself.
        refetchInterval: 60_000,
    });
    const add = mayMute && (
        <Button size="sm" onClick={() => setAdding(true)}>
            <Plus />
            {t("alerts:mute.add")}
        </Button>
    );
    return (
        <PageBody>
            <DataTable<AlertMute>
                mode="server"
                id="alert-mutes"
                noun="mute"
                state={FIXED_TABLE}
                columns={columns}
                page={page}
                rowID={(m) => m.id}
                toolbar={add}
                empty={<StateView state="empty" icon={<BellOff />} title={t("alerts:mute.none")} description={t("alerts:mute.noneWhy")} action={add} />}
            />
            {access.known && !mayMute && <p className="text-xs text-text-muted">{access.need("alerts:ack")}{t("common:fullStop")}</p>}
            {adding && <MuteDialog projectID={project.id} onClose={() => setAdding(false)} />}
        </PageBody>
    );
}

function timeText(t: T, m: AlertMute): string {
    const times = t("alerts:mute.fromTo", span(m.starts_at_ms, m.ends_at_ms));
    if (muteState(m) === "running") {
        const minutes = Math.ceil((m.ends_at_ms - Date.now()) / 60_000);
        return t("alerts:mute.untilLeft", { time: at(m.ends_at_ms), left: formatSeconds(minutes * 60) });
    }
    return m.ended_by ? t("alerts:mute.endedEarly", { span: times, who: personName(t, m.ended_by_name) }) : times;
}

const muteColumns = (t: T, mayMute: boolean): ServerColumn<AlertMute>[] => [
    {
        id: "state",
        header: t("alerts:column.state"),
        phone: "beside",
        cell: (m) => {
            const state = muteState(m);
            return <Badge tone={TONES[state]}>{t(`alerts:mute.state.${state}`)}</Badge>;
        },
    },
    {
        id: "hosts",
        header: t("alerts:column.hosts"),
        primary: true,
        cell: (m) => <HostsOf mute={m} />,
    },
    { id: "rule", header: t("alerts:column.rule"), phone: "left", className: secondary, cell: ruleOf },
    { id: "time", header: t("alerts:mute.time"), phone: "below", className: `${secondary} whitespace-normal`, cell: (m) => timeText(t, m) },
    { id: "reason", header: t("alerts:mute.why"), phone: "below", className: `${secondary} whitespace-normal wrap-anywhere`, cell: (m) => m.reason },
    { id: "who", header: t("alerts:mute.who"), phone: "right", className: secondary, cell: (m) => whoMade(t, m) },
    ...(mayMute
        ? [
              {
                  id: "actions",
                  header: t("alerts:column.actions"),
                  actions: true,
                  phone: "below" as const,
                  cell: (m: AlertMute) => muteState(m) !== "over" && <MuteActions mute={m} />,
              },
          ]
        : []),
];
