import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ALL_PROJECTS, answerAccountEvents } from "@/lib/api";
import { humanizeError } from "@/lib/humanizeError";
import { useAlertChannels } from "@/lib/queries/alerts";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";
import { useT } from "@/i18n";

// AccountHint asks once for the server, after an upgrade, whether its channels
// are told of accounts and rights. Who may not read those is not asked.
export default function AccountHint() {
    const t = useT();
    const queries = useQueryClient();
    const { data } = useAlertChannels(ALL_PROJECTS);
    const { can } = useAccess();
    const answer = useMutation({
        mutationFn: answerAccountEvents,
        onSuccess: () => queries.invalidateQueries({ queryKey: qk.alertChannels(ALL_PROJECTS) }),
        onError: (e) => toast.error(humanizeError(e)),
    });
    if (!data?.ask_account_events || !can("activity:read")) return null;
    return (
        <Alert
            title={t("alerts:accounts.ask")}
            action={
                <div className="flex flex-wrap gap-2">
                    <Button size="sm" disabled={answer.isPending} onClick={() => answer.mutate(true)}>
                        {t("alerts:accounts.turnOn", { count: data.channels.length })}
                    </Button>
                    <Button size="sm" variant="outline" disabled={answer.isPending} onClick={() => answer.mutate(false)}>
                        {t("alerts:accounts.leaveOff")}
                    </Button>
                </div>
            }
        >
            {t("alerts:accounts.askWhy")}
        </Alert>
    );
}
