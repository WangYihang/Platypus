import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import Card from "@/components/Card";
import CenteredPage from "@/components/CenteredPage";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { shareUsageStatistics, type UsageStatistics } from "@/lib/api/usageStatistics";
import { usePageTitle } from "@/lib/pageTitle";
import { qk } from "@/lib/queryKeys";
import UsageMessage from "@/pages/usageStatistics/UsageMessage";
import { useAnswer, useUsageStatistics } from "@/pages/usageStatistics/useAnswer";

// ShareUsage is the last step of the first setup, if this server has somebody
// to send usage statistics to and nobody has answered yet.
export default function ShareUsage({ onDone }: { onDone: () => void }) {
    const { data, isPending } = useUsageStatistics();
    const [asked, setAsked] = useState<UsageStatistics>();
    if (data?.ask && !asked) setAsked(data);
    const over = !isPending && !data?.ask && !asked;
    useEffect(() => {
        if (over) onDone();
    }, [over, onDone]);
    if (!asked) {
        return (
            <CenteredPage>
                <StateView state="loading" />
            </CenteredPage>
        );
    }
    return <Question state={asked} onDone={onDone} />;
}

function Question({ state, onDone }: { state: UsageStatistics; onDone: () => void }) {
    const t = useT();
    const heading = usePageTitle();
    const answer = useAnswer("top-center"); // not over the buttons
    const client = useQueryClient();
    // The answer is no from here on: whoever closes the page has not agreed and
    // is not asked again. Share waits for it, so that it comes after it.
    const no = useRef<Promise<unknown>>(undefined);
    useEffect(() => {
        no.current = shareUsageStatistics(false).then((now) => client.setQueryData(qk.usageStatistics(), now), () => undefined);
    }, [client]);

    async function share() {
        await no.current;
        answer.mutate(true, { onSuccess: onDone });
    }

    return (
        <CenteredPage>
            <h1 ref={heading} className="text-xl font-semibold">
                {t("statistics:question")}
            </h1>
            <p className="mt-2 mb-6 text-text-secondary">{t("statistics:what")}</p>
            <Card>
                <div className="grid gap-3 text-sm text-text-secondary">
                    <p>{t("statistics:not")}</p>
                    <UsageMessage title={t("statistics:show")} state={state} />
                    <p>{t("statistics:later")}</p>
                    <div className="mt-1 grid grid-cols-2 gap-3">
                        <Button type="button" variant="outline" disabled={answer.isPending} onClick={onDone}>
                            {t("statistics:no")}
                        </Button>
                        <Button type="button" variant="outline" disabled={answer.isPending} onClick={() => void share()}>
                            {t("statistics:yes")}
                        </Button>
                    </div>
                </div>
            </Card>
        </CenteredPage>
    );
}
