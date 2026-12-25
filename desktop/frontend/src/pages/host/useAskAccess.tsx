import { Suspense, lazy, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import type { HostTag } from "@/lib/api";
import { type AccessChange, accessChanges, membersQuery, withTag } from "@/lib/hostLimit";
import { useAccess } from "@/lib/useAccess";

const AccessDialog = lazy(() => import("./AccessDialog"));

/** Runs a change of the tag key; null takes it away. */
export type AskAccess = (key: string, value: string | null, run: () => Promise<unknown>) => void;

// useAskAccess asks before a change of a host's tags if somebody gets or loses
// the host by it. Whoever may not make such a change is refused by the server.
export function useAskAccess(projectID: string, tags: readonly HostTag[]) {
    const queryClient = useQueryClient();
    const { can } = useAccess(projectID);
    const [asking, setAsking] = useState(false);
    const [error, setError] = useState<unknown>(null);
    const [open, setOpen] = useState<{ key: string; changes: AccessChange[]; run: () => Promise<unknown> } | null>(null);

    async function check(key: string, value: string | null, run: () => Promise<unknown>) {
        setAsking(true);
        setError(null);
        try {
            const members = can("projects:settings") ? await queryClient.fetchQuery({ ...membersQuery(projectID), staleTime: 0 }) : [];
            const changes = accessChanges(members, [withTag(tags, key, value)]);
            if (changes.length > 0) setOpen({ key, changes, run });
            else run().catch(() => undefined); // the mutation shows its error
        } catch (e) {
            setError(e);
        } finally {
            setAsking(false);
        }
    }

    const ask: AskAccess = (key, value, run) => void check(key, value, run);
    const dialog = open && (
        <Suspense>
            <AccessDialog projectID={projectID} tag={open.key} changes={open.changes} onConfirm={open.run} onClose={() => setOpen(null)} />
        </Suspense>
    );
    return { ask, asking, error, dialog };
}
