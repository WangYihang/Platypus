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
import { t, useT } from "@/i18n";

const TONES = { pending: "neutral", sent: "success", failed: "danger" } as const;

type Delivery = Pick<AlertDelivery, "id" | "state" | "attempts" | "next_attempt_at_ms" | "error" | "finished_at_ms">;

function when(d: Delivery) {
    if (d.state === "pending" && d.next_attempt_at_ms) {
        return t(d.attempts > 0 ? "alerts:delivery.nextAttempt" : "alerts:delivery.toBeSent", { time: clockTime(Math.max(d.next_attempt_at_ms, Date.now())) ?? "" });
    }
    return d.finished_at_ms ? clockTime(d.finished_at_ms) : undefined;
}

// DeliveryRow is a list item: what a channel was told, whether it arrived
// and, for a message that failed, a button to send it again.
export default function DeliveryRow({ delivery: d, children }: { delivery: Delivery; children: ReactNode }) {
    const t = useT();
    const project = useCurrentProject();
    const mayManage = useAccess(project.id).can("alerts:manage");
    const client = useQueryClient();
    const retry = useMutation({
        mutationFn: (id: string) => retryAlertDelivery(project.id, id),
        onSuccess: () => toast.success(t("alerts:delivery.sentAgain")),
        onError: (e) => toast.error(t("alerts:delivery.againFailed", { error: humanizeError(e) })),
        onSettled: () => client.invalidateQueries({ queryKey: qk.alerts(project.id) }),
    });
    return (
        <li className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <Badge tone={TONES[d.state]}>{t(`alerts:delivery.${d.state}`)}</Badge>
            <span>{children}</span>
            <span className="text-text-secondary">{when(d)}</span>
            {d.error && (
                <span className={d.state === "failed" ? "text-danger" : "text-text-secondary"}>
                    {t("alerts:delivery.error", { error: d.error, count: d.attempts })}
                </span>
            )}
            {mayManage && d.state === "failed" && (
                <Button size="sm" variant="outline" loading={retry.isPending} onClick={() => d.id && retry.mutate(d.id)}>
                    {t("alerts:delivery.again")}
                </Button>
            )}
        </li>
    );
}
