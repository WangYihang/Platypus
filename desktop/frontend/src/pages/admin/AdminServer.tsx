import { edition } from "@edition/index";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import AutoGrid from "@/components/AutoGrid";
import Card from "@/components/Card";
import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import MetricCard from "@/components/MetricCard";
import Mono from "@/components/Mono";
import PageShell from "@/components/PageShell";
import Sparkline from "@/components/Sparkline";
import StateView from "@/components/StateView";
import { type ServerInfo, getServerInfo } from "@/lib/api";
import { fullVersion, versionLabel } from "@/lib/build";
import { formatBytes, formatUptimeSeconds } from "@/lib/format";
import { qk } from "@/lib/queryKeys";
import { locale, useT } from "@/i18n";
import UsageNotice from "@/pages/usageStatistics/UsageNotice";

import NewVersionAlert from "./NewVersionAlert";
import ServerBackupCard from "./ServerBackupCard";
import ServerChecks from "./ServerChecks";
import StorageCard from "./StorageCard";

const POLL_MS = 1_000;
// One minute of history.
const SAMPLES = 60;

type Metric = "mem_alloc_bytes" | "goroutines" | "cpu_percent";

// useServerMetrics polls the server's figures while the page is open and
// keeps the last minute of them.
function useServerMetrics() {
    const query = useQuery({ queryKey: qk.serverInfo(), queryFn: getServerInfo, refetchInterval: POLL_MS });
    const [history, setHistory] = useState<{ at: number; samples: ServerInfo[] }>({ at: 0, samples: [] });
    if (query.data && query.dataUpdatedAt !== history.at) {
        setHistory({ at: query.dataUpdatedAt, samples: [...history.samples, query.data].slice(-SAMPLES) });
    }
    return {
        query,
        series: (m: Metric) => history.samples.map((s) => s[m]).filter((v): v is number => v !== undefined),
    };
}

// AdminServer is /admin/server: how the server process is doing, and what
// it runs.
export default function AdminServer() {
    const t = useT();
    const { query, series } = useServerMetrics();
    const info = query.data;
    return (
        <PageShell title={t("layout:nav.serverStatus")} subtitle={t("admin:server.subtitle")}>
            <NewVersionAlert />
            <UsageNotice />
            <ServerChecks />
            {!info ? (
                <StateView state="loading" what={t("admin:server.what")} error={query.error} onRetry={query.refetch} />
            ) : (
                <>
                    <InlineError error={query.error} what={t("admin:server.refreshFailed")} onRetry={query.refetch} />
                    <div className="flex flex-col gap-3">
                        <p className="text-sm text-text-secondary">{t("admin:server.live")}</p>
                        <Metrics info={info} at={query.dataUpdatedAt} series={series} />
                    </div>
                    <StorageCard />
                    <ServerBackupCard />
                    {edition.ServerCards && <edition.ServerCards />}
                    <Card header={t("admin:server.build")}>
                        <Build info={info} />
                    </Card>
                </>
            )}
        </PageShell>
    );
}

function Metrics({ info, at, series }: { info: ServerInfo; at: number; series: (m: Metric) => number[] }) {
    const t = useT();
    const chart = (m: Metric, title: string) => <Sparkline values={series(m)} title={title} width={96} height={20} />;
    const uptime = info.started_at_unix && Math.floor(at / 1000) - info.started_at_unix;
    return (
        <AutoGrid minSize={200} gap={3}>
            <MetricCard label={t("admin:server.memory")} value={formatBytes(info.mem_alloc_bytes)} hint={chart("mem_alloc_bytes", t("admin:server.lastMinute", { what: t("admin:server.memory") }))} />
            <MetricCard label={t("admin:server.goroutines")} value={info.goroutines ?? "—"} hint={chart("goroutines", t("admin:server.lastMinute", { what: t("admin:server.goroutines") }))} />
            <MetricCard
                label="CPU"
                value={info.cpu_percent === undefined ? "—" : `${Math.round(info.cpu_percent)}%`}
                hint={
                    <span title={t("admin:server.cpuHint")}>
                        {chart("cpu_percent", t("admin:server.lastMinute", { what: "CPU" }))}
                    </span>
                }
            />
            <MetricCard label={t("admin:server.uptime")} value={formatUptimeSeconds(uptime)} hint={t("admin:server.started", { time: new Date(info.started_at).toLocaleString(locale()) })} />
            {/* Only a global administrator gets these. */}
            {info.live_host_count !== undefined && (
                <MetricCard label={t("admin:server.hosts")} value={info.live_host_count} hint={t("admin:server.hostsAll", { n: info.host_count ?? "—" })} />
            )}
            {info.live_session_count !== undefined && (
                <MetricCard
                    label={t("admin:server.sessions")}
                    value={info.live_session_count}
                    hint={t("admin:server.sessionsAll", { n: info.total_session_count ?? "—" })}
                />
            )}
        </AutoGrid>
    );
}

function Build({ info }: { info: ServerInfo }) {
    const t = useT();
    const version = versionLabel(info.version);
    const repo = info.git_repo || "WangYihang/Platypus";
    return (
        <DataList
            items={[
                {
                    label: t("admin:server.version"),
                    // The releases are of the open edition.
                    value: info.edition ? (
                        <Mono>{fullVersion(info)}</Mono>
                    ) : (
                        <a
                            href={`https://github.com/${repo}/releases/tag/${version}`}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="underline underline-offset-2"
                        >
                            <Mono>{version}</Mono>
                        </a>
                    ),
                },
                { label: t("admin:server.commit"), value: <Mono>{info.commit}</Mono> },
                { label: t("admin:server.built"), value: info.date },
                { label: t("admin:server.webCommit"), value: <Mono>{__APP_COMMIT__}</Mono> },
                { label: t("admin:server.ingress"), value: info.public_addr && <Mono>{info.public_addr}</Mono> },
            ]}
        />
    );
}
