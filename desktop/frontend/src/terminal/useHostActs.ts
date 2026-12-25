import { useEffect } from "react";
import { toast } from "sonner";

import { t } from "@/i18n";
import { getSessionUser } from "@/lib/auth";
import { type HostActPayload, NotifyEvent, onNotify } from "@/lib/notify";

import { knownAct } from "./ShellStrips";
import { useTerminals } from "./terminals";

/** Notes at the open terminals what others are about to do to their hosts. */
export function useHostActs(): void {
    useEffect(
        () =>
            onNotify(NotifyEvent.HostAct, (data) => {
                const act = data as HostActPayload;
                const { shells, open, activeID, addAct, activate } = useTerminals.getState();
                const there = shells.filter((s) => s.host.id === act.host_id);
                if (!there.length || !knownAct(act.action) || act.user_id === getSessionUser()?.id) return;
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
