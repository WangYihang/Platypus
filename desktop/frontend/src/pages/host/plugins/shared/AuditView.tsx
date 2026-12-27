import type { ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";

import StateView from "@/components/StateView";
import type { AuditRefreshed, HostAudit, InventoryFinding } from "@/lib/api";
import type { InventoryKind } from "@/lib/inventoryKinds";
import { type Noun, counted } from "@/lib/nouns";

import type { PluginUIProps } from "../registry";
import AuditFindings from "./AuditFindings";
import AuditHead from "./AuditHead";
import { useT } from "@/i18n";

export type HostProps = Pick<PluginUIProps, "projectID" | "hostID" | "active">;

// AuditView is the view of a stored inventory whose items are in one table:
// the head, the findings, and children once there is something.
export default function AuditView({
    projectID,
    hostID,
    active,
    kind,
    what,
    none,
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
    /** "the credential files", for StateView. */
    what: string;
    /** Says that they were not collected yet. */
    none: string;
    /** One item. */
    noun: Noun;
    icon: ReactNode;
    /** What the view says before the first collection. */
    hint: string;
    queryKey: readonly unknown[];
    api: {
        get: (pid: string, hid: string) => Promise<HostAudit>;
        refresh: (pid: string, hid: string) => Promise<AuditRefreshed | undefined>;
    };
    /** What a finding offers under its text; null for a kind without findings. */
    findings: ((f: InventoryFinding) => ReactNode) | null;
    /** Says that the policy does not collect this on the host, not on demand either. */
    off?: ReactNode;
    children: (audit: HostAudit) => ReactNode;
}) {
    const t = useT();
    const query = useQuery({ queryKey, queryFn: () => api.get(projectID, hostID), enabled: active });
    const audit = query.data;
    if (!audit) return <StateView state="loading" what={what} error={query.error} onRetry={query.refetch} />;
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
                    const res = await api.refresh(projectID, hostID);
                    return res && { items: res.items, findings: findings ? res.findings : undefined };
                }}
                collected={({ items }) => counted(t, noun, items, items)}
            />
            {audit.collected ? (
                <>
                    {findings && <AuditFindings audit={audit} more={findings} />}
                    {children(audit)}
                </>
            ) : (
                !off && <StateView state="empty" icon={icon} title={none} description={hint} />
            )}
        </div>
    );
}
