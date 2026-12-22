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
import { formatBytes, formatUptimeSeconds } from "@/lib/format";
import { qk } from "@/lib/queryKeys";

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

// The server reports its version with or without the "v" of its tag.
export const versionLabel = (v: string) => `v${v.replace(/^v+/, "")}`;

// AdminServer is /admin/server: how the server process is doing, and what
// it runs.
export default function AdminServer() {
    const { query, series } = useServerMetrics();
    const info = query.data;
    return (
        <PageShell title="Server status" subtitle="The server process that answers you, updated every second.">
            {!info ? (
                <StateView state="loading" what="the server status" error={query.error} onRetry={query.refetch} />
            ) : (
                <>
                    <InlineError error={query.error} what="Could not refresh" onRetry={query.refetch} />
                    <Metrics info={info} at={query.dataUpdatedAt} series={series} />
                    <Card header="Build">
                        <Build info={info} />
                    </Card>
                </>
            )}
        </PageShell>
    );
}

function Metrics({ info, at, series }: { info: ServerInfo; at: number; series: (m: Metric) => number[] }) {
    const chart = (m: Metric, title: string) => <Sparkline values={series(m)} title={title} width={96} height={20} />;
    const uptime = info.started_at_unix && Math.floor(at / 1000) - info.started_at_unix;
    return (
        <AutoGrid minSize={200} gap={3}>
            <MetricCard label="Memory" value={formatBytes(info.mem_alloc_bytes)} hint={chart("mem_alloc_bytes", "Memory, last minute")} />
            <MetricCard label="Goroutines" value={info.goroutines ?? "—"} hint={chart("goroutines", "Goroutines, last minute")} />
            <MetricCard
                label="CPU"
                value={info.cpu_percent === undefined ? "—" : `${Math.round(info.cpu_percent)}%`}
                hint={
                    <span title="Of one core: more than 100% means several cores are busy">
                        {chart("cpu_percent", "CPU, last minute")}
                    </span>
                }
            />
            <MetricCard label="Uptime" value={formatUptimeSeconds(uptime)} hint={`Started ${new Date(info.started_at).toLocaleString()}`} />
            <MetricCard label="Hosts online" value={info.live_host_count ?? "—"} hint={`${info.host_count ?? "—"} in all projects`} />
            <MetricCard
                label="Live sessions"
                value={info.live_session_count ?? info.session_count}
                hint={`${info.total_session_count ?? "—"} since the server was set up`}
            />
        </AutoGrid>
    );
}

function Build({ info }: { info: ServerInfo }) {
    const version = versionLabel(info.version);
    const repo = info.git_repo || "WangYihang/Platypus";
    return (
        <DataList
            items={[
                {
                    label: "Server version",
                    value: (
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
                { label: "Commit", value: <Mono>{info.commit}</Mono> },
                { label: "Built", value: info.date },
                { label: "Web UI commit", value: <Mono>{__APP_COMMIT__}</Mono> },
                { label: "Ingress", value: info.public_addr && <Mono>{info.public_addr}</Mono> },
            ]}
        />
    );
}
