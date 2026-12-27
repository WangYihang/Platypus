import { useCallback, useEffect, useMemo, useRef } from "react";
import { useMutationState } from "@tanstack/react-query";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { type T, useT } from "@/i18n";
import type { Acting } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

import { clockTime, useInventoryStatus } from "./CollectionStatus";

/** What is being done to a row; asked for here a moment ago, it has no time yet. */
export type ActingNow = Pick<Acting, "target" | "action"> & Partial<Acting>;

type At = readonly [projectID: string, hostID: string, kind: Acting["kind"]];

/** The key of a mutation that does something to a container or service. Below that of the
 *  status, which is looked at while it runs. Its variables are an ActingNow. */
export const actKey = ([projectID, hostID, kind]: At) => [...qk.inventoryStatus(projectID, hostID), "act", kind];

/** useActing says what is being done to a container or service now, also what was begun
 *  before the page was opened, or by somebody else. ended loads the list again. */
export function useActing(at: At, active: boolean, ended: () => void) {
    const [projectID, hostID, kind] = at;
    const status = useInventoryStatus(projectID, hostID, active).data;
    const stored = useMemo(() => status?.actions.filter((a) => a.kind === kind) ?? [], [status, kind]);
    const own = useMutationState({
        filters: { mutationKey: actKey(at), status: "pending" },
        select: (m) => m.state.variables as ActingNow,
    });
    const before = useRef(stored);
    useEffect(() => {
        if (before.current.some((b) => !stored.some((a) => a.target === b.target))) ended();
        before.current = stored;
    });
    return useCallback((target: string): ActingNow | undefined => [...stored, ...own].find((a) => a.target === target), [stored, own]);
}

export const actDone = (t: T, what: string) => toast.success(t("common:background.done", { what }));

/** It stays until it is closed: nobody waits in front of it. */
export const actFailed = (t: T, what: string, error: unknown) =>
    toast.error(t("common:background.failed", { what }), { description: humanizeError(error), duration: Infinity });

/** In the place of the state while something is done to it. */
export function ActingState({ action, since_unix }: ActingNow) {
    const t = useT();
    return (
        <span className="inline-flex flex-wrap items-baseline gap-x-2">
            <Badge dot tone="info">
                {t(`system:shared.acting.${action}`)}
            </Badge>
            {since_unix && <span className="text-xs text-text-secondary">{t("system:shared.acting.since", { when: clockTime(since_unix) })}</span>}
        </span>
    );
}
