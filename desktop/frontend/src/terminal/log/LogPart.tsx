import { useQuery } from "@tanstack/react-query";

import CopyButton from "@/components/CopyButton";
import OptionSelect from "@/components/OptionSelect";
import StateView from "@/components/StateView";
import { useShell } from "@/layout/ProjectShell";
import { useRouteHost } from "@/layout/useRouteHost";
import { listPreparations } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";
import { logText } from "@/preparation/log";
import { type T, useT } from "@/i18n";

import DockControls from "../DockControls";
import PanelTabs from "../PanelTabs";
import { AGENT, type LogHost, PREPARATION, logHost, useTerminals } from "../terminals";
import ChannelSelect, { TRIGGER } from "./ChannelSelect";
import LogLines from "./LogLines";
import { type HostLog, isPlugin, notForwarded, useHostLog } from "./channels";

/** The host whose log is shown: that of the page, or on a page without a host
 *  the one that is chosen. */
function useShownHost() {
    const { project } = useShell();
    const chosen = useTerminals((s) => s.log.host);
    const page = useRouteHost();
    const hosts = useLogHosts(project?.id ?? chosen?.projectID);
    if (page.hostID) return { ofPage: true, hosts, host: page.host && logHost(page.host) };
    return { ofPage: false, hosts, host: hosts.find((h) => h.id === chosen?.id) ?? hosts[0] };
}

/** LogPart is a log of a host in the dock. */
export default function LogPart({ toggle }: { toggle: () => void }) {
    const round = useTerminals((s) => s.log.round);
    const channel = useTerminals((s) => s.log.channel);
    const { host, hosts, ofPage } = useShownHost();
    const log = useHostLog(host, channel);
    return (
        <div className="flex min-h-0 flex-1 flex-col">
            <div className="flex h-9 shrink-0 items-center gap-1 px-2 md:px-6">
                <PanelTabs />
                <span className="ml-auto flex min-w-0 items-center">{host && <Which host={host} hosts={ofPage ? undefined : hosts} log={log} />}</span>
                <DockControls toggle={toggle} />
            </div>
            {host && log.lines.length > 0 ? (
                <Lines key={`${host.id} ${log.channel} ${round}`} host={host} log={log} />
            ) : (
                <NoLines hasHost={ofPage || !!host} log={log} />
            )}
        </div>
    );
}

/** Which log it is. The hosts are there on a page without a host. */
function Which({ host, hosts, log }: { host: LogHost; hosts?: LogHost[]; log: HostLog }) {
    const t = useT();
    const { maximized, showLog } = useTerminals();
    return (
        <>
            {hosts && <HostSelect hosts={hosts} value={host} />}
            {/* The page, which names the host, is covered. */}
            {!hosts && maximized && <span className="truncate px-2 text-xs text-text-secondary">{host.name}</span>}
            <ChannelSelect log={log} onChange={(channel) => showLog({ host, channel })} />
            {log.lines.length > 0 && <CopyButton iconOnly text={logText(log.lines)} label={t("hostLog:copy")} />}
        </>
    );
}

function Lines({ host, log }: { host: LogHost; log: HostLog }) {
    const t = useT();
    const { channel, lines, preparation } = log;
    const asked = useTerminals((s) => s.log.round);
    const round = preparation?.rounds.find((r) => r.id === asked);
    const silent = isPlugin(channel) && !lines.some((l) => l.text);
    const note = asked && !round ? t("hostLog:gone") : silent ? whyNone(log, t) : isOffline(log) && t("hostLog:empty.offline");
    return <LogLines lines={lines} single={isPlugin(channel)} from={round?.started_at} label={t("hostLog:of", { host: host.name })} note={note} />;
}

const isOffline = ({ channel, logs }: HostLog) => channel !== PREPARATION && logs?.forwarding.streaming === false;

/** Why the agent or a plugin has no lines here. It never says that all is well. */
function whyNone({ channel, logs }: HostLog, t: T): string | undefined {
    if (channel === PREPARATION) return t("hostLog:noneRound");
    if (!logs) return undefined;
    const why = notForwarded(logs.forwarding);
    if (why) return t(`hostLog:empty.${why}`);
    const none = channel === AGENT ? t("hostLog:empty.agent", { level: t(`logs:level.${logs.forwarding.level}`) }) : t("hostLog:empty.plugin");
    return t("hostLog:empty.both", { none, since: t("hostLog:empty.since", { time: clockTime(logs.since) ?? "" }) });
}

function NoLines({ hasHost, log }: { hasHost: boolean; log: HostLog }) {
    const t = useT();
    const waits = hasHost && (log.loading || !!log.error);
    return (
        <div className="flex min-h-0 flex-1 flex-col justify-center overflow-auto border-t border-border bg-main">
            {waits ? (
                <StateView state="loading" error={log.error} onRetry={log.refetch} />
            ) : (
                <StateView state="empty" title={t("hostLog:none")} description={hasHost ? whyNone(log, t) : t("hostLog:noHost")} />
            )}
        </div>
    );
}

function HostSelect({ hosts, value }: { hosts: LogHost[]; value: LogHost }) {
    const t = useT();
    const { log, showLog } = useTerminals();
    return (
        <OptionSelect
            size="sm"
            aria-label={t("hostLog:host")}
            value={value.id}
            onChange={(id) => showLog({ host: hosts.find((h) => h.id === id), channel: log.channel })}
            options={hosts.map((h) => ({ value: h.id, label: h.name }))}
            className={TRIGGER}
        />
    );
}

/** The hosts whose log can be chosen: the one seen last, those with a terminal, and those with a round. */
function useLogHosts(projectID = ""): LogHost[] {
    const { shells, log } = useTerminals();
    const { data = [] } = useQuery({ queryKey: qk.preparations(projectID), queryFn: () => listPreparations(projectID), enabled: projectID !== "" });
    const all: LogHost[] = [
        ...(log.host ? [log.host] : []),
        ...shells.map((s) => logHost(s.host)),
        ...data.map((h) => ({ id: h.host_id, projectID, name: h.name })),
    ];
    return [...new Map(all.filter((h) => h.projectID === projectID).map((h) => [h.id, h])).values()];
}
