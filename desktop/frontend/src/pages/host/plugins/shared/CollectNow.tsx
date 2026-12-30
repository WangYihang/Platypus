import { useEffect, useRef } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { RotateCw } from "lucide-react";
import { toast } from "sonner";

import { type ReadName, cancelBulkTask } from "@/lib/api";
import { Button } from "@/components/ui/button";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { readStatus } from "@/lib/readStatus";

import { HostActionButton, useWhyNot } from "../../HostContext";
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
    const now = readStatus(status, read);
    const reading = !!now?.reading_since_unix;
    const waitsAs = now?.waiting_task_id;
    const mayNot = useWhyNot("inventory:refresh");
    // Who cancelled it need not be told that it did not start.
    const cancelled = useRef(false);
    const run = useMutation({
        // The status is looked at while it runs.
        mutationKey: qk.inventoryStatus(projectID, hostID),
        mutationFn: collect,
        onMutate: () => void (cancelled.current = false),
        onSuccess: (result) => {
            reload();
            toast.success(result === undefined ? t("system:shared.readEnded") : said(result));
        },
        onError: (e) => cancelled.current || toast.error(humanizeError(e)),
        onSettled: () => void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) }),
    });
    const cancel = useMutation({
        mutationFn: (id: string) => cancelBulkTask(projectID, id),
        onSuccess: () => void (cancelled.current = true),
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
        <>
            {waitsAs && !mayNot && (
                <Button type="button" size="sm" variant="ghost" loading={cancel.isPending} onClick={() => cancel.mutate(waitsAs)}>
                    {t("common:actions.cancel")}
                </Button>
            )}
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
        </>
    );
}
