import { useQuery } from "@tanstack/react-query";

import Card from "@/components/Card";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import UsageDocument from "@/components/UsageDocument";
import { useT } from "@/i18n";
import { getUsageStatistics } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

// UsageStatisticsCard is the part of the server settings about the usage
// statistics. A server without an address to send them to has none.
export default function UsageStatisticsCard() {
    const t = useT();
    const { data, error, refetch } = useQuery({ queryKey: qk.usageStatistics(), queryFn: getUsageStatistics });
    if (error) return <InlineError error={error} what={t("statistics:what")} onRetry={refetch} />;
    if (!data?.available) return null;
    return (
        <Card header={t("statistics:title")} data-testid="usage-statistics">
            <div className="flex flex-col gap-3 text-sm">
                <p>{t("statistics:intro")}</p>
                {data.document && data.fields && (
                    <Disclosure summary={t("statistics:document")}>
                        <UsageDocument document={data.document} fields={data.fields} />
                    </Disclosure>
                )}
            </div>
        </Card>
    );
}
