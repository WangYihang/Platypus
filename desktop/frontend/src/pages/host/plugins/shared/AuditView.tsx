import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";

import StateView from "@/components/StateView";
import type { AuditRefreshed, HostAudit, InventoryFinding } from "@/lib/api";
import type { InventoryKind } from "@/lib/inventoryKinds";

import type { PluginUIProps } from "../registry";
import AuditFindings from "./AuditFindings";
import AuditHead from "./AuditHead";

export type HostProps = Pick<PluginUIProps, "projectID" | "hostID" | "active">;

// AuditView is the view of a stored inventory whose items are in one table:
// the head, the findings, and children once there is something.
export default function AuditView({
    projectID,
    hostID,
    active,
    kind,
    what,
    noun,
    icon,
    hint,
    queryKey,
    api,
    findings,
    off,
    children,
}: HostProps & {
    kind: InventoryKind;
    /** "credential files", for the texts. */
    what: string;
    /** One item and many of them. */
    noun: readonly [one: string, many: string];
    icon: ReactNode;
    /** What the view says before the first collection. */
    hint: string;
    queryKey: readonly unknown[];
    api: {
        get: (pid: string, hid: string) => Promise<HostAudit>;
        refresh: (pid: string, hid: string) => Promise<AuditRefreshed>;
    };
    /** What a finding offers under its text; null for a kind without findings. */
    findings: ((f: InventoryFinding) => ReactNode) | null;
    /** Says that the policy does not collect this on the host, not on demand either. */
    off?: ReactNode;
    children: (audit: HostAudit) => ReactNode;
}) {
    const query = useQuery({ queryKey, queryFn: () => api.get(projectID, hostID), enabled: active });
    const audit = query.data;
    if (!audit) return <StateView state="loading" what={`the ${what}`} error={query.error} onRetry={query.refetch} />;
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                projectID={projectID}
                hostID={hostID}
                active={active}
                kind={kind}
                off={off}
                audit={audit}
                query={query}
                queryKey={queryKey}
                collect={async () => {
                    const { items, findings: found } = await api.refresh(projectID, hostID);
                    return { items, findings: findings ? found : undefined };
                }}
                collected={({ items }) => `${items} ${noun[items === 1 ? 0 : 1]}`}
            />
            {audit.collected ? (
                <>
                    {findings && <AuditFindings audit={audit} more={findings} />}
                    {children(audit)}
                </>
            ) : (
                !off && <StateView state="empty" icon={icon} title={`The ${what} were not collected yet`} description={hint} />
            )}
        </div>
    );
}
