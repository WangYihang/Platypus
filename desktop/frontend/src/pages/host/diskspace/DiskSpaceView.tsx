import { useQuery, useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";

import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import OptionSelect from "@/components/OptionSelect";
import StateView from "@/components/StateView";
import UsageBar from "@/components/UsageBar";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { type DiskSpaceProgress, type FileSystemSpace, getDiskSpaceResult, getHostDiskSpace, searchDiskSpace } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { formatBytes } from "@/lib/format";
import { qk } from "@/lib/queryKeys";
import { clockTime, formatSeconds } from "@/lib/time";

import { HostActionButton } from "../HostContext";
import type { PluginUIProps } from "../plugins/registry";
import Result from "./Result";

const COUNT = new Intl.NumberFormat("en");
const share = (fs: FileSystemSpace) => (fs.total_bytes ? (100 * fs.used_bytes) / fs.total_bytes : 0);
const took = (ms: number) => (ms < 1000 ? "less than a second" : formatSeconds(ms / 1000));

/** What uses the space of a file system (#582). Nothing is read from the host
 *  until somebody asks for it. ?mount= chooses the file system. */
export default function DiskSpaceView({ projectID, hostID, active }: PluginUIProps) {
    const [params, setParams] = useSearchParams();
    const list = useQuery({
        queryKey: qk.hostDiskSpace(projectID, hostID),
        queryFn: () => getHostDiskSpace(projectID, hostID),
        enabled: active,
    });
    if (!list.data) return <StateView state="loading" what="the file systems" error={list.error} onRetry={list.refetch} />;
    const { file_systems: all = [], unavailable } = list.data;
    const why = unavailable && <InlineError error={new ApiError(409, JSON.stringify(unavailable))} what="This host cannot be searched now" onRetry={list.refetch} />;
    if (all.length === 0) {
        return why ?? <StateView state="empty" title="No file systems" description="Only file systems on disks of the host are searched." />;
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
                        aria-label="File system"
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
                <UsageBar value={share(fs)} label={`Usage of ${fs.mountpoint}`} />
                <span className="text-text-secondary">
                    {formatBytes(fs.used_bytes)} of {formatBytes(fs.total_bytes)} used on <Mono>{fs.device}</Mono> ({fs.type})
                </span>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border px-4 py-3 text-sm">
                {search.progress ? (
                    <>
                        <Progress {...search.progress} />
                        <Button size="sm" variant="outline" onClick={search.cancel}>
                            Cancel
                        </Button>
                    </>
                ) : (
                    <>
                        <p className="min-w-0 flex-1 basis-72 text-text-secondary">
                            Reads the names and sizes of all files on <Mono>{fs.mountpoint}</Mono>, at the lowest priority. No file is opened.{" "}
                            {last
                                ? `The last search was ${clockTime(last.searched_at_unix * 1000)} and took ${took(last.duration_ms)}.`
                                : "Not searched yet: a million files take seconds on an SSD and minutes on a hard disk. It ends after 10 minutes at the latest."}{" "}
                            You can cancel it at any time.
                        </p>
                        <HostActionButton needs="files:read" size="sm" disabled={blocked} onClick={() => void search.start()}>
                            {last ? "Search again" : "Search what uses the space"}
                        </HostActionButton>
                    </>
                )}
            </div>
            <InlineError error={search.error} what="The search did not finish" />
            {last && (result.data ? <Result result={result.data} /> : <StateView state="loading" what="the last result" error={result.error} onRetry={result.refetch} />)}
        </>
    );
}

function Progress({ files, bytes, elapsed_ms }: DiskSpaceProgress) {
    return (
        <span role="status" className="flex items-center gap-2 tabular-nums">
            <Spinner />
            Searching: {COUNT.format(files)} files, {formatBytes(bytes)}, {formatSeconds(elapsed_ms / 1000)}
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
            client.setQueryData(qk.hostDiskSpace(projectID, hostID, mountpoint), found);
            await client.invalidateQueries({ queryKey: qk.hostDiskSpace(projectID, hostID), exact: true });
        } catch (e) {
            if (!abort.signal.aborted) setError(e);
        }
        setProgress(null);
    }
    return { progress, error, start, cancel: () => running.current?.abort() };
}
