import { type ComponentProps, createContext, useContext } from "react";

import { Button } from "@/components/ui/button";
import type { Host, HostSysInfo, SessionRow } from "@/lib/api";
import type { Access, Permission } from "@/lib/permissions";

// HostContext is what the page of one host shares with its views.
export interface HostContextValue {
    host: Host;
    // The host's row id. Its agent has an id of its own (host.agent_id).
    hostID: string;
    access: Access;
    // The host's agent answers now. Without it the views show stored data.
    live: boolean;
    // The plugins enabled on the host; null while that is not known.
    installed: ReadonlySet<string> | null;
    sessions: readonly SessionRow[];
    sysInfo: HostSysInfo | null;
    sysInfoError: unknown;
    // When sysInfo was read, in ms; 0 before the first answer.
    sysInfoAt: number;
    refreshSysInfo: () => void;
}

const HostContextInternal = createContext<HostContextValue | null>(null);

export const HostContextProvider = HostContextInternal.Provider;

export function useHostContext(): HostContextValue {
    const ctx = useContext(HostContextInternal);
    if (!ctx) throw new Error("useHostContext must be used inside <HostContextProvider>");
    return ctx;
}

// HostActionButton is a button that makes the host do something. While the
// host is offline, or the caller lacks the permission for it, it is disabled and
// says why.
export function HostActionButton({ needs, ...button }: ComponentProps<typeof Button> & { needs: Permission }) {
    const ctx = useContext(HostContextInternal);
    let why = "";
    if (ctx && !ctx.live) why = "The host is offline";
    if (ctx?.access.known && !ctx.access.can(needs)) why = ctx.access.need(needs);
    if (!why) return <Button {...button} />;
    return (
        // A disabled button has no tooltip of its own.
        <span title={why} className="inline-flex">
            <Button {...button} disabled />
        </span>
    );
}
