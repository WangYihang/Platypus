import type { Host, HostSysInfo } from "@/lib/api";

// reported is what is known of the host: what the agent says now, and where
// it says nothing, or is away, what the server stored of it.
export function reported(host: Host, info: HostSysInfo | null): Host & Partial<HostSysInfo> {
    const now = Object.entries(info ?? {}).filter(([, v]) => v !== undefined && v !== null && v !== "" && v !== 0);
    return { ...host, ...Object.fromEntries(now) };
}
