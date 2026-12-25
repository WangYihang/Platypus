import { useQuery, useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";

import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import OptionSelect from "@/components/OptionSelect";
import StateView from "@/components/StateView";
import UsageBar from "@/components/UsageBar";
import Trans from "@/i18n/Trans";
import { t, useT } from "@/i18n";
import { Button } from "@/components/ui/button";
import { type DiskSpaceProgress, type FileSystemSpace, getDiskSpaceResult, getHostDiskSpace, searchDiskSpace } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { formatBytes } from "@/lib/format";
import { written } from "@/lib/nouns";
import { qk } from "@/lib/queryKeys";
import { clockTime, formatSeconds } from "@/lib/time";

import DiskForecastLine from "../DiskForecastLine";
import { HostActionButton } from "../HostContext";
import type { PluginUIProps } from "../plugins/registry";
import Result from "./Result";

const share = (fs: FileSystemSpace) => (fs.total_bytes ? (100 * fs.used_bytes) / fs.total_bytes : 0);
const took = (ms: number) => (ms < 1000 ? t("diskSpace:search.instant") : formatSeconds(ms / 1000));

/** What uses the space of a file system (#582). Nothing is read from the host
 *  until somebody asks for it. ?mount= chooses the file system. */
export default function DiskSpaceView({ projectID, hostID, active }: PluginUIProps) {
    const [params, setParams] = useSearchParams();
    const t = useT();
    const list = useQuery({
        queryKey: qk.hostDiskSpace(projectID, hostID),
        queryFn: () => getHostDiskSpace(projectID, hostID),
        enabled: active,
    });
    if (!list.data) return <StateView state="loading" what={t("diskSpace:what.fileSystems")} error={list.error} onRetry={list.refetch} />;
    const { file_systems: all = [], unavailable } = list.data;
    const why = unavailable && <InlineError error={new ApiError(409, JSON.stringify(unavailable))} what={t("diskSpace:blocked")} onRetry={list.refetch} />;
    if (all.length === 0) {
        return why ?? <StateView state="empty" title={t("diskSpace:none.title")} description={t("diskSpace:none.why")} />;
    }
    const fullest = all.reduce((a, b) => (share(b) > share(a) ? b : a));
    const chosen = all.find((fs) => fs.mountpoint === params.get("mount")) ?? fullest;
    return (
        <div className="flex flex-col gap-5">
            {why}
            <FileSystem
                key={chosen.mountpoint}
                projectID={projectID}
                hostID={hostID}
                fs={chosen}
                blocked={!!unavailable}
                choose={(disabled) => (
                    <OptionSelect
                        disabled={disabled}
                        aria-label={t("diskSpace:fileSystem")}
                        className="max-w-full font-mono text-xs"
                        value={chosen.mountpoint}
                        onChange={(mount) => setParams({ mount }, { replace: true })}
                        options={all.map((fs) => ({ value: fs.mountpoint, label: `${fs.mountpoint}  ${Math.round(share(fs))}%` }))}
                    />
                )}
            />
        </div>
    );
}

interface Props {
    projectID: string;
    hostID: string;
    fs: FileSystemSpace;
    blocked: boolean;
    choose: (disabled: boolean) => ReactNode;
}

function FileSystem({ projectID, hostID, fs, blocked, choose }: Props) {
    const t = useT();
    const last = fs.last_search;
    const search = useSearch(projectID, hostID, fs.mountpoint);
    const result = useQuery({
        queryKey: qk.hostDiskSpace(projectID, hostID, fs.mountpoint),
        queryFn: () => getDiskSpaceResult(projectID, hostID, fs.mountpoint),
        enabled: !!last,
    });
    return (
        <>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
                {choose(!!search.progress)}
                <UsageBar value={share(fs)} label={t("diskSpace:usageOf", { mount: fs.mountpoint })} />
                <span className="text-text-secondary">
                    <Trans
                        k="diskSpace:used"
                        values={{ used: formatBytes(fs.used_bytes), total: formatBytes(fs.total_bytes), device: fs.device, type: fs.type }}
                        parts={{ mono: <Mono /> }}
                    />
                </span>
            </div>
            {fs.forecast && <DiskForecastLine of={fs.forecast} />}
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border px-4 py-3 text-sm">
                {search.progress ? (
                    <>
                        <Progress {...search.progress} />
                        <Button size="sm" variant="outline" onClick={search.cancel}>
                            {t("diskSpace:search.cancel")}
                        </Button>
                    </>
                ) : (
                    <>
                        <p className="min-w-0 flex-1 basis-72 text-text-secondary">
                            <Trans
                                k={last ? "diskSpace:search.known" : "diskSpace:search.never"}
                                values={{
                                    mount: fs.mountpoint,
                                    time: (last && clockTime(last.searched_at_unix * 1000)) ?? "",
                                    took: last ? took(last.duration_ms) : "",
                                }}
                                parts={{ mono: <Mono /> }}
                            />
                        </p>
                        <HostActionButton needs="files:read" size="sm" disabled={blocked} onClick={() => void search.start()}>
                            {t(last ? "diskSpace:search.again" : "diskSpace:search.first")}
                        </HostActionButton>
                    </>
                )}
            </div>
            <InlineError error={search.error} what={t("diskSpace:search.failed")} />
            {last && (result.data ? <Result result={result.data} /> : <StateView state="loading" what={t("diskSpace:what.result")} error={result.error} onRetry={result.refetch} />)}
        </>
    );
}

function Progress({ files, bytes, elapsed_ms }: DiskSpaceProgress) {
    const t = useT();
    return (
        <span role="status" className="tabular-nums">
            {t("diskSpace:search.progress", { count: files, n: written(files), size: formatBytes(bytes), time: formatSeconds(elapsed_ms / 1000) })}
        </span>
    );
}

/** One search of a file system. It is cancelled when its page closes. */
function useSearch(projectID: string, hostID: string, mountpoint: string) {
    const client = useQueryClient();
    const [progress, setProgress] = useState<DiskSpaceProgress | null>(null);
    const [error, setError] = useState<unknown>(null);
    const running = useRef<AbortController>(null);
    useEffect(() => () => running.current?.abort(), []);

    async function start() {
        const abort = new AbortController();
        running.current = abort;
        setError(null);
        setProgress({ files: 0, directories: 0, bytes: 0, elapsed_ms: 0 });
        try {
            const found = await searchDiskSpace(projectID, hostID, mountpoint, { signal: abort.signal, onProgress: setProgress });
            if (!found) throw new Error(t("diskSpace:search.brokenOff"));
            client.setQueryData(qk.hostDiskSpace(projectID, hostID, mountpoint), found);
            await client.invalidateQueries({ queryKey: qk.hostDiskSpace(projectID, hostID), exact: true });
        } catch (e) {
            if (!abort.signal.aborted) setError(e);
        }
        setProgress(null);
    }
    return { progress, error, start, cancel: () => running.current?.abort() };
}
