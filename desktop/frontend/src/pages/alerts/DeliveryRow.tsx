import type { ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type AlertDelivery, retryAlertDelivery } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";
import { clockTime } from "@/lib/time";
import { useAccess } from "@/lib/useAccess";

const TONES = { pending: "neutral", sent: "success", failed: "danger" } as const;

type Delivery = Pick<AlertDelivery, "id" | "state" | "attempts" | "next_attempt_at_ms" | "error" | "finished_at_ms">;

function when(d: Delivery) {
    if (d.state === "pending" && d.next_attempt_at_ms) {
        return `${d.attempts > 0 ? "next attempt" : "to be sent"} ${clockTime(Math.max(d.next_attempt_at_ms, Date.now()))}`;
    }
    return d.finished_at_ms ? clockTime(d.finished_at_ms) : undefined;
}

// DeliveryRow is a list item: what a channel was told, whether it arrived
// and, for a message that failed, a button to send it again.
export default function DeliveryRow({ delivery: d, children }: { delivery: Delivery; children: ReactNode }) {
    const project = useCurrentProject();
    const mayManage = useAccess(project.id).can("alerts:manage");
    const client = useQueryClient();
    const retry = useMutation({
        mutationFn: (id: string) => retryAlertDelivery(project.id, id),
        onSuccess: () => toast.success("It is sent again within seconds"),
        onError: (e) => toast.error(`Could not send it again: ${humanizeError(e)}`),
        onSettled: () => client.invalidateQueries({ queryKey: qk.alerts(project.id) }),
    });
    return (
        <li className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <Badge tone={TONES[d.state]}>{d.state}</Badge>
            <span>{children}</span>
            <span className="text-text-secondary">{when(d)}</span>
            {d.error && (
                <span className={d.state === "failed" ? "text-danger" : "text-text-secondary"}>
                    {d.error} ({d.attempts} {d.attempts === 1 ? "attempt" : "attempts"})
                </span>
            )}
            {mayManage && d.state === "failed" && (
                <Button size="sm" variant="outline" loading={retry.isPending} onClick={() => d.id && retry.mutate(d.id)}>
                    Send again
                </Button>
            )}
        </li>
    );
}
