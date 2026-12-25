import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { useT, type T } from "@/i18n";
import { type Alert, type TakenAlerts, releaseAlert, takeAlerts } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { only } from "@/lib/list";
import { personName } from "@/lib/personName";
import { qk } from "@/lib/queryKeys";

/** useHolder takes alerts for the caller and gives one back. */
export function useHolder(projectID: string) {
    const t = useT();
    const client = useQueryClient();
    const after = {
        onError: (e: unknown) => toast.error(t("alerts:people.failed", { error: humanizeError(e) })),
        onSettled: () => client.invalidateQueries({ queryKey: qk.alerts(projectID) }),
    };
    const take = useMutation({
        mutationFn: ({ alerts, over = false }: { alerts: readonly Alert[]; over?: boolean }) => takeAlerts(projectID, alerts.map((a) => a.id), over),
        onSuccess: (res) => tell(t, res),
        ...after,
    });
    const release = useMutation({
        mutationFn: (alert: Alert) => releaseAlert(projectID, alert.id),
        onSuccess: (n) => (n > 0 ? toast.success(t("alerts:people.givenBack")) : toast.info(t("alerts:people.changed"))),
        ...after,
    });
    return { take: take.mutate, release: release.mutate, busy: take.isPending || release.isPending };
}

function tell(t: T, { taken, others }: TakenAlerts) {
    if (taken > 0) toast.success(t("alerts:people.taken", { count: taken }));
    const who = only([...new Set(others.map((o) => personName(t, o.taken_by_name)))]);
    if (others.length > 0) toast.info(who ? t("alerts:people.theyHave", { who, count: others.length }) : t("alerts:people.othersHave", { count: others.length }));
    else if (taken === 0) toast.info(t("alerts:people.changed"));
}
