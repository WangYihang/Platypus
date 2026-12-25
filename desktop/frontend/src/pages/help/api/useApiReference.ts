import { useQuery } from "@tanstack/react-query";

// Not through "@/lib/api": it would be part of the first page.
import { getApiReference } from "@/lib/api/reference";
import { getServerInfo } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

/** The routes of the server that is open, and its version. */
export function useApiReference() {
    const version = useQuery({ queryKey: qk.serverInfo(), queryFn: getServerInfo, staleTime: Infinity }).data?.version;
    return { version, ...useQuery({ queryKey: qk.apiReference(version), queryFn: getApiReference, staleTime: Infinity }) };
}
