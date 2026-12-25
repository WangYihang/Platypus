import { type ReactNode, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import CheckboxLabel from "@/components/CheckboxLabel";
import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import { type Host, joinKeysOfHost, revokeJoinKey } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

// useRejoin is for a dialog that takes a host out of the project: it says that
// the host can join again while its join key is good (#680), and offers to
// revoke the key. Call revoke before the host is taken out.
export function useRejoin(host: Host, open: boolean): { hint: ReactNode; revoke: () => Promise<void> } {
    const t = useT();
    const queryClient = useQueryClient();
    const { can } = useAccess(host.project_id);
    const [chosen, setChosen] = useState(false);
    const { data: keys = [], error, refetch } = useQuery({
        queryKey: qk.joinKeysOfHost(host.project_id, host.id),
        queryFn: () => joinKeysOfHost(host.project_id, host.id),
        enabled: open && can("hosts:enroll"),
    });

    async function revoke() {
        if (!chosen) return;
        try {
            for (const k of keys) await revokeJoinKey(host.project_id, k.key_id);
        } finally {
            await queryClient.invalidateQueries({ queryKey: qk.joinKeys(host.project_id) });
        }
    }

    const hint = error ? (
        <InlineError error={error} onRetry={refetch} />
    ) : keys.length > 0 ? (
        <div className="grid gap-2">
            <Alert tone="warning">{t("host:rejoin.what", { keys: keys.map((k) => k.description || k.key_id).join(", ") })}</Alert>
            <CheckboxLabel checked={chosen} onChange={setChosen}>{t("host:rejoin.revoke")}</CheckboxLabel>
        </div>
    ) : null;
    return { hint, revoke };
}
