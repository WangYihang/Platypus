import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { type ScriptFields, countScriptHosts, getScript, listNewHostRuns, listReadyScripts, listScripts } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

// The server tells of every run; this is for a run that was left out, which
// nothing tells of.
const POLL_MS = 60_000;

/** All scripts of a project, each with its last run. */
export function useScripts(projectID: string, enabled = true) {
    return useQuery({ queryKey: qk.scriptList(projectID), queryFn: () => listScripts(projectID), refetchInterval: POLL_MS, enabled });
}

/** Those that come with the server: they change only with it. */
export function useReadyScripts(projectID: string) {
    return useQuery({ queryKey: qk.readyScripts(projectID), queryFn: () => listReadyScripts(projectID), staleTime: Infinity });
}

/** What ran on a host because it was new. */
export function useNewHostRuns(projectID: string, hostID: string, enabled: boolean) {
    return useQuery({ queryKey: qk.newHostRuns(projectID, hostID), queryFn: () => listNewHostRuns(projectID, hostID), refetchInterval: POLL_MS, enabled });
}

/** One script with its text. */
export function useScript(projectID: string, id: string, enabled = true) {
    return useQuery({ queryKey: qk.script(projectID, id), queryFn: () => getScript(projectID, id), refetchInterval: POLL_MS, enabled });
}

/** The hosts a script would run on now. */
export function useScriptHosts(projectID: string, of: Pick<ScriptFields, "scope" | "interpreter">) {
    return useQuery({
        queryKey: qk.scriptHosts(projectID, of),
        queryFn: () => countScriptHosts(projectID, of),
        placeholderData: keepPreviousData,
    });
}
