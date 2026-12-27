import { useEffect, useRef } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { RotateCw } from "lucide-react";
import { toast } from "sonner";

import type { ReadName } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { readStatus } from "@/lib/readStatus";

import { HostActionButton } from "../../HostContext";
import { useInventoryStatus } from "./CollectionStatus";
import { useT } from "@/i18n";

// CollectNow asks the host for a kind of inventory now, instead of at the
// next connect or on the schedule. The server goes on when the page is closed.
export default function CollectNow<T>({
    projectID,
    hostID,
    read,
    collect,
    reload,
    said,
    label,
}: {
    projectID: string;
    hostID: string;
    /** What the inventory status calls it. */
    read: ReadName;
    /** Undefined: it took longer, and is stored. */
    collect: () => Promise<T | undefined>;
    /** Loads again what shows the data. */
    reload: () => void;
    /** What came of it. */
    said: (result: T) => string;
    label?: string;
}) {
    const t = useT();
    const queryClient = useQueryClient();
    const status = useInventoryStatus(projectID, hostID, true).data;
    const reading = !!readStatus(status, read)?.reading_since_unix;
    const run = useMutation({
        // The status is looked at while it runs.
        mutationKey: qk.inventoryStatus(projectID, hostID),
        mutationFn: collect,
        onSuccess: (result) => {
            reload();
            toast.success(result === undefined ? t("system:shared.readEnded") : said(result));
        },
        onError: (e) => toast.error(humanizeError(e)),
        onSettled: () => void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) }),
    });
    // One that was begun before the page was opened, or by somebody else.
    const was = useRef(false);
    useEffect(() => {
        if (was.current && !reading && !run.isPending) reload();
        was.current = reading;
    });
    return (
        <HostActionButton
            needs="inventory:refresh"
            type="button"
            size="sm"
            variant="outline"
            loading={run.isPending || reading}
            onClick={() => run.mutate()}
        >
            <RotateCw />
            {label ?? t("system:shared.collectNow")}
        </HostActionButton>
    );
}
