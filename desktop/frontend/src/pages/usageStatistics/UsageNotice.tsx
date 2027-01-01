import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

import UsageMessage from "./UsageMessage";
import { useAnswer, useUsageStatistics } from "./useAnswer";

// UsageNotice asks the administrators of a server that was set up before the
// question was part of it, until one of them answers. It is on one page only.
export default function UsageNotice() {
    const t = useT();
    const { data } = useUsageStatistics();
    const answer = useAnswer();
    if (!data?.ask) return null;
    const button = (share: boolean, label: string) => (
        <Button size="sm" variant="outline" disabled={answer.isPending} onClick={() => answer.mutate(share)}>
            {label}
        </Button>
    );
    return (
        <Alert
            tone="info"
            title={t("statistics:question")}
            action={
                <div className="grid grid-cols-2 gap-2">
                    {button(false, t("statistics:no"))}
                    {button(true, t("statistics:yes"))}
                </div>
            }
        >
            <div className="grid gap-2">
                <p>{t("statistics:what")}</p>
                <p>{t("statistics:not")}</p>
                <p>{t("statistics:once")}</p>
                <UsageMessage title={t("statistics:show")} state={data} />
            </div>
        </Alert>
    );
}
