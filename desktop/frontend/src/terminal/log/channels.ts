import { useQuery } from "@tanstack/react-query";

import type { Preparation } from "@/lib/api";
import { type HostLogForwarding, type HostLogs, hostLogs } from "@/lib/api/hostLogs";
import { useInstalledPluginIDs } from "@/lib/installedPlugins";
import { useHost } from "@/lib/queries/hosts";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { type Line, ownLine, pluginLines, preparationLines } from "@/preparation/log";
import { usePreparation } from "@/preparation/usePreparation";
import { nameOf } from "@/preparation/words";

import { AGENT, type LogHost, PREPARATION } from "../terminals";

/** What the server keeps of one host at most. */
const LINES = 1000;
const REFRESH_MS = 5000;

/** A plugin whose log can be chosen, and how many lines it wrote. */
export interface PluginChannel {
    id: string;
    name: string;
    wrote: number;
}

export interface HostLog {
    /** The channel that is shown: the one asked for, if the host has it. */
    channel: string;
    /** PREPARATION and AGENT, as far as the user may read them. */
    own: string[];
    plugins: PluginChannel[];
    lines: Line[];
    /** How the lines of the agent and the plugins come here. */
    logs?: Pick<HostLogs, "forwarding" | "since">;
    preparation?: Preparation;
    loading: boolean;
    error: unknown;
    refetch: () => void;
}

/** Those that wrote something first, then by name. */
function pluginChannels(ids: Iterable<string>, counts: Record<string, number>): PluginChannel[] {
    return [...new Set([...ids, ...Object.keys(counts)])]
        .filter((id) => id !== AGENT)
        .map((id) => ({ id, name: nameOf(id), wrote: counts[id] ?? 0 }))
        .sort((a, b) => Number(b.wrote > 0) - Number(a.wrote > 0) || a.name.localeCompare(b.name));
}

const asked = (channel: string) => (channel === PREPARATION ? { limit: 1 } : channel === AGENT ? { limit: LINES, source: AGENT } as const : { limit: LINES, plugin: channel });

const linesOf = (channel: string, p: Preparation | undefined, logs: HostLogs | undefined): Line[] => {
    if (channel === PREPARATION) return p ? preparationLines(p) : [];
    const written = (logs?.entries ?? []).map(ownLine);
    if (channel === AGENT) return written;
    return [...(p ? pluginLines(p, channel) : []), ...written].sort((a, b) => a.at - b.at);
};

/** What a host's logs are made of, each only for who may read it. */
function useSources(host: LogHost | undefined, wanted: string) {
    const { id = "", projectID = "" } = host ?? {};
    const { can } = useAccess(projectID);
    const [mayPrepare, mayRead] = [can("plugins:read"), can("hosts:logs")];
    const { data: row } = useHost(projectID, id);
    const preparation = usePreparation(mayPrepare ? { id, project_id: projectID, preparing: row?.preparing } : undefined, true);
    const installed = useInstalledPluginIDs(projectID, (mayPrepare && mayRead && row?.online && row.agent_id) || "");
    const logs = useQuery({
        queryKey: qk.hostLogs(projectID, id, wanted),
        queryFn: () => hostLogs(projectID, id, asked(wanted)),
        enabled: mayRead && id !== "",
        refetchInterval: REFRESH_MS,
        retry: false,
        // The numbers of the other channels stay while the lines of one are read.
        placeholderData: (before, q) => (q?.queryKey[2] === id ? before : undefined),
    });
    return { mayPrepare, mayRead, preparation, installed, logs };
}
type Sources = ReturnType<typeof useSources>;

function pluginsOf({ mayRead, preparation, installed, logs }: Sources): PluginChannel[] {
    if (!mayRead) return [];
    const prepared = preparation.data?.plugins.map((p) => p.plugin_id) ?? [];
    return pluginChannels([...prepared, ...(installed.ids ?? [])], logs.data?.counts ?? {});
}

function isLoading({ mayPrepare, mayRead, preparation, installed, logs }: Sources, wanted: string, found: boolean): boolean {
    const lines = logs.isPending || (wanted !== PREPARATION && logs.isPlaceholderData);
    return (mayPrepare && preparation.isPending) || (mayRead && lines) || (!found && installed.isLoading);
}

/** useHostLog is one of the logs of a host, read again while it is open. */
export function useHostLog(host: LogHost | undefined, wanted: string): HostLog {
    const from = useSources(host, wanted);
    const { preparation, logs } = from;
    const own = [...(from.mayPrepare ? [PREPARATION] : []), ...(from.mayRead ? [AGENT] : [])];
    const plugins = pluginsOf(from);
    const found = own.includes(wanted) || plugins.some((p) => p.id === wanted);
    const loading = isLoading(from, wanted, found);
    const channel = found || loading ? wanted : (own[0] ?? PREPARATION);
    const source = channel === PREPARATION ? preparation : logs;
    return {
        channel,
        own,
        plugins,
        lines: loading ? [] : linesOf(channel, preparation.data, logs.data),
        logs: logs.data,
        preparation: preparation.data,
        loading,
        error: source.data ? undefined : source.error,
        refetch: () => void source.refetch(),
    };
}

export const isPlugin = (channel: string) => channel !== PREPARATION && channel !== AGENT;

/** Why no line of the agent or a plugin comes here. */
export const notForwarded = ({ supported, level }: HostLogForwarding) => (!supported ? "unsupported" : level === "off" ? "off" : undefined);
