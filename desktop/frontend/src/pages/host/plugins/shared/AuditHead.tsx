import type { ReactNode } from "react";
import { type UseQueryResult, useQueryClient } from "@tanstack/react-query";

import InlineError from "@/components/InlineError";
import Toolbar from "@/components/Toolbar";
import type { InventoryHead, InventoryPolicyMode, SeverityCounts } from "@/lib/api";
import type { InventoryKind } from "@/lib/inventoryKinds";

import type { PluginUIProps } from "../registry";
import { NotCovered } from "./AuditFindings";
import CollectNow from "./CollectNow";
import CollectionStatus from "./CollectionStatus";
import { RedactionNotice } from "./InventoryNotice";

const OWNERS_MISSING =
    "The agent is too old to say who owns a file, so files of another user are not found. Upgrade it.";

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
    collect: () => Promise<T>;
    /** What was collected, for "Collected …". Findings are said too, for a kind that has any. */
    collected: (result: T) => string;
    /** Shown in place of "Collect now". */
    off?: ReactNode;
    /** What is missing beside the reasons of the collection. */
    notes?: readonly string[];
}) {
    const queryClient = useQueryClient();
    return (
        <div className="grid gap-3">
            <Toolbar
                actions={off ? undefined : (
                    <CollectNow
                        projectID={projectID}
                        hostID={hostID}
                        collect={collect}
                        done={(res) => {
                            void queryClient.invalidateQueries({ queryKey });
                            if (!res.findings) return `Collected ${collected(res)}`;
                            const found = Object.values(res.findings).reduce((a, b) => a + b, 0);
                            return `Collected ${collected(res)}, ${found} ${found === 1 ? "finding" : "findings"}`;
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
            <NotCovered notes={[...(audit.incomplete_reasons ?? []), ...(audit.owners_missing ? [OWNERS_MISSING] : []), ...notes]} />
        </div>
    );
}
