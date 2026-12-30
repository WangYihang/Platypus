import { type ComponentProps, createContext, useContext } from "react";

import GatedButton from "@/components/GatedButton";
import type { Button } from "@/components/ui/button";
import type { Host, HostSysInfo } from "@/lib/api";
import { type Access, type Permission, whyNot } from "@/lib/permissions";
import { useT } from "@/i18n";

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
    // It is new, and its plugins are being installed.
    preparing?: boolean;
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

// useWhyNot is why the caller may not do on this host what takes all of
// these permissions, or "".
export function useWhyNot(...needs: Permission[]): string {
    return whyNot(useContext(HostContextInternal)?.access, ...needs);
}

/** Why the host refuses to be changed, or "" if it does not (#710). */
export function useLookOnly(): string {
    const t = useT();
    return useContext(HostContextInternal)?.host.look_only ? t("common:lookOnly.why") : "";
}

// HostActionButton is a button that makes the host do something. While the
// host is offline, or the caller lacks the permission for it, it is disabled and
// says why. So it is when there is another reason, otherwise.
export function HostActionButton({ needs, otherwise = "", ...button }: ComponentProps<typeof Button> & { needs: Permission; otherwise?: string }) {
    const t = useT();
    const ctx = useContext(HostContextInternal);
    const why = whyNot(ctx?.access, needs) || (ctx && !ctx.live ? t("common:host.isOffline") : otherwise);
    return <GatedButton why={why} {...button} />;
}
