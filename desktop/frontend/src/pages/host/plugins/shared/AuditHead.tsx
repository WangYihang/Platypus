import type { ReactNode } from "react";
import { type UseQueryResult, useQueryClient } from "@tanstack/react-query";

import InlineError from "@/components/InlineError";
import Toolbar from "@/components/Toolbar";
import type { InventoryHead, InventoryPolicyMode, SeverityCounts } from "@/lib/api";
import type { InventoryKind } from "@/lib/inventoryKinds";
import { counted } from "@/lib/nouns";

import type { PluginUIProps } from "../registry";
import { NotCovered } from "./AuditFindings";
import CollectNow from "./CollectNow";
import CollectionStatus from "./CollectionStatus";
import { RedactionNotice } from "./InventoryNotice";
import { useT } from "@/i18n";


// AuditHead is the top of the view of a stored inventory with findings:
// when it was collected, collecting now, and what is missing.
export default function AuditHead<T extends { findings?: SeverityCounts }>({
    projectID,
    hostID,
    active,
    kind,
    audit,
    query,
    queryKey,
    collect,
    collected,
    off,
    notes = [],
}: Pick<PluginUIProps, "projectID" | "hostID" | "active"> & {
    kind: InventoryKind;
    audit: InventoryHead & { policy_mode: InventoryPolicyMode; owners_missing?: boolean };
    query: Pick<UseQueryResult, "error" | "refetch">;
    queryKey: readonly unknown[];
    collect: () => Promise<T | undefined>;
    /** What was collected, for "Collected …". Findings are said too, for a kind that has any. */
    collected: (result: T) => string;
    /** Shown in place of "Collect now". */
    off?: ReactNode;
    /** What is missing beside the reasons of the collection. */
    notes?: readonly string[];
}) {
    const t = useT();
    const queryClient = useQueryClient();
    return (
        <div className="grid gap-3">
            <Toolbar
                actions={off ? undefined : (
                    <CollectNow
                        projectID={projectID}
                        hostID={hostID}
                        read={kind}
                        collect={collect}
                        reload={() => void queryClient.invalidateQueries({ queryKey })}
                        said={(res) => {
                            const items = collected(res);
                            if (!res.findings) return t("system:shared.collected", { items });
                            const found = Object.values(res.findings).reduce((a, b) => a + b, 0);
                            return t("system:shared.collectedWithFindings", { items, findings: counted(t, "finding", found, found) });
                        }}
                    />
                )}
            >
                <CollectionStatus
                    projectID={projectID}
                    hostID={hostID}
                    kind={kind}
                    active={active}
                    // Listed below, all of them.
                    hideWarnings={audit.collected}
                />
            </Toolbar>
            {off}
            <InlineError error={query.error} onRetry={query.refetch} />
            <RedactionNotice policyMode={audit.policy_mode} />
            <NotCovered notes={[...(audit.incomplete_reasons ?? []), ...(audit.owners_missing ? [t("system:shared.ownersMissing")] : []), ...notes]} />
        </div>
    );
}
