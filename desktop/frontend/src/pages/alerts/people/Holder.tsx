import { UserCheck } from "lucide-react";

import RelativeTime from "@/components/RelativeTime";
import { Alert as Box } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { Alert } from "@/lib/api";
import { getSessionUser } from "@/lib/auth";
import { personName } from "@/lib/personName";

import { useHolder } from "./useHolder";

// Holder says who works on an alert, or who had it when it ended. Whoever may
// can take it, also from somebody else, and give their own back.
export default function Holder({ alert: a, mayTake }: { alert: Alert; mayTake: boolean }) {
    const t = useT();
    const { take, release, busy } = useHolder(a.project_id);
    if (!a.taken_by) return null;
    const open = a.state === "open";
    const mine = a.taken_by === getSessionUser()?.id;
    const who = personName(t, a.taken_by_name);
    const title = mine && open ? t("alerts:people.youWork") : t(open ? "alerts:people.works" : "alerts:people.had", { who });
    return (
        <Box
            tone={open ? "info" : "neutral"}
            icon={<UserCheck className={open ? "text-info" : undefined} />}
            data-testid="alert-holder"
            title={title}
            action={
                open &&
                mayTake && (
                    <Button size="sm" variant="outline" loading={busy} onClick={() => (mine ? release(a) : take({ alerts: [a], over: true }))}>
                        {t(mine ? "alerts:people.giveBack" : "alerts:people.takeOver")}
                    </Button>
                )
            }
        >
            <Trans k="alerts:people.since" parts={{ time: <RelativeTime value={new Date(a.taken_at_ms ?? 0)} /> }} />
        </Box>
    );
}
