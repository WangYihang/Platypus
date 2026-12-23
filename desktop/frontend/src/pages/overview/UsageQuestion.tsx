import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import InlineError from "@/components/InlineError";
import UsageDocument from "@/components/UsageDocument";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { getUsageStatistics, shareUsageStatistics } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useAccess } from "@/lib/useAccess";

// UsageQuestion asks once whether this server may share usage statistics:
// one who may answer for the server, when it has its first host; and again
// after a yes if what is sent has changed, which the number shows. Both
// answers look alike, and nothing is sent before a yes.
export default function UsageQuestion() {
    const t = useT();
    const client = useQueryClient();
    const mayAnswer = useAccess().can("admin:settings");
    const { data } = useQuery({ queryKey: qk.usageStatistics(), queryFn: getUsageStatistics, enabled: mayAnswer });
    const answer = useMutation({
        mutationFn: shareUsageStatistics,
        onSuccess: (now) => {
            client.setQueryData(qk.usageStatistics(), now);
            if (now.sharing) toast.success(t("statistics:ask.thanks"));
        },
    });
    if (!mayAnswer || !data?.ask || !data.document) return null;
    const button = (share: boolean) => (
        <Button
            size="sm"
            variant="outline"
            disabled={answer.isPending}
            loading={answer.isPending && answer.variables === share}
            onClick={() => answer.mutate(share)}
        >
            {t(share ? "statistics:ask.yes" : "statistics:ask.no")}
        </Button>
    );
    return (
        <Card header={t("statistics:ask.title")} data-testid="usage-question">
            <div className="flex flex-col gap-3 text-sm">
                {data.id && <p>{t("statistics:ask.changed")}</p>}
                <p>
                    {t("statistics:ask.about")} {!data.id && t("statistics:ask.first")}
                </p>
                <p>{t("statistics:number", { days: data.keep_days })}</p>
                <UsageDocument title={t("statistics:document.now")} document={data.document} fields={data.fields ?? []} />
                <p className="text-text-secondary">
                    <Trans
                        k="statistics:ask.once"
                        parts={{ settings: <Link to="/admin/settings" className="underline" /> }}
                    />
                </p>
                <InlineError error={answer.error} />
                <div className="flex gap-2">
                    {button(false)}
                    {button(true)}
                </div>
            </div>
        </Card>
    );
}
