import { useEffect } from "react";
import { toast } from "sonner";

import { t } from "@/i18n";
import { type HostActPayload, NotifyEvent, onNotify } from "@/lib/notify";
import { isForUser } from "@/share/ActStrips";

import { useTerminals } from "./terminals";

/** Notes at the open terminals what others do to their hosts, and how it ended. */
export function useHostActs(): void {
    useEffect(() => onNotify(NotifyEvent.HostActEnded, (data) => useTerminals.getState().endAct(data as HostActPayload)), []);
    useEffect(
        () =>
            onNotify(NotifyEvent.HostAct, (data) => {
                const act = data as HostActPayload;
                const { shells, open, activeID, addAct, activate } = useTerminals.getState();
                const there = shells.filter((s) => s.host.id === act.host_id);
                if (!there.length || !isForUser(act)) return;
                addAct(act);
                if (open && there.some((s) => s.id === activeID)) return;
                toast.warning(t("share:actHidden", { host: there[0]!.label }), {
                    id: `act ${act.host_id}`,
                    action: { label: t("share:owner.show"), onClick: () => activate(there[0]!.id) },
                });
            }),
        [],
    );
}
