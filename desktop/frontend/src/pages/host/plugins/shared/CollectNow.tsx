import { useMutation, useQueryClient } from "@tanstack/react-query";
import { RotateCw } from "lucide-react";
import { toast } from "sonner";

import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

import { HostActionButton } from "../../HostContext";
import { useT } from "@/i18n";

// CollectNow asks the host for a kind of inventory now, instead of at the
// next connect or on the schedule.
export default function CollectNow<T>({
    projectID,
    hostID,
    collect,
    done,
    label,
}: {
    projectID: string;
    hostID: string;
    collect: () => Promise<T>;
    // Reloads what shows the data, and says what came of it.
    done: (result: T) => string;
    label?: string;
}) {
    const t = useT();
    const queryClient = useQueryClient();
    const run = useMutation({
        mutationFn: collect,
        onSuccess: (result) => toast.success(done(result)),
        onError: (e) => toast.error(humanizeError(e)),
        onSettled: () => void queryClient.invalidateQueries({ queryKey: qk.inventoryStatus(projectID, hostID) }),
    });
    return (
        <HostActionButton
            needs="inventory:refresh"
            type="button"
            size="sm"
            variant="outline"
            loading={run.isPending}
            onClick={() => run.mutate()}
        >
            <RotateCw />
            {label ?? t("system:shared.collectNow")}
        </HostActionButton>
    );
}
