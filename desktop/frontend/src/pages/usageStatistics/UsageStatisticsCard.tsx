import Card from "@/components/Card";
import InlineError from "@/components/InlineError";
import Mono from "@/components/Mono";
import SettingRow from "@/components/SettingRow";
import { Switch } from "@/components/ui/switch";
import { locale, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { UsageStatistics } from "@/lib/api/usageStatistics";

import UsageMessage from "./UsageMessage";
import { useAnswer, useUsageStatistics } from "./useAnswer";

// UsageStatisticsCard is the switch in the server settings. A server whose
// build has nobody to send to has none.
export default function UsageStatisticsCard() {
    const t = useT();
    const { data, error, refetch } = useUsageStatistics();
    const answer = useAnswer();
    if (error) return <InlineError error={error} what={t("statistics:title")} onRetry={refetch} />;
    if (!data?.available) return null;
    const on = data.sharing && !data.off_by;
    return (
        <Card header={t("statistics:title")} data-testid="usage-statistics">
            <div className="flex flex-col gap-3">
                <SettingRow
                    borderless
                    htmlFor="usage-statistics-share"
                    label={t("statistics:share")}
                    description={
                        <div className="grid gap-1.5">
                            <p>{t("statistics:what")}</p>
                            <p>{t("statistics:not")}</p>
                            <p className="text-text-primary">
                                <When state={data} />
                            </p>
                            {data.off_by && data.sharing && <p className="text-text-primary">{t("statistics:again")}</p>}
                        </div>
                    }
                >
                    <Switch
                        id="usage-statistics-share"
                        checked={on}
                        disabled={!!data.off_by || answer.isPending}
                        onCheckedChange={(share) => answer.mutate(share)}
                    />
                </SettingRow>
                {on && data.last ? (
                    <UsageMessage title={t("statistics:last")} state={data} last />
                ) : (
                    <UsageMessage title={t("statistics:now")} state={data} />
                )}
            </div>
        </Card>
    );
}

const date = (at = "") => new Date(at).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" });

const OFF_BY = { usage_statistics: "PLATYPUS_USAGE_STATISTICS", do_not_track: "DO_NOT_TRACK" };

function When({ state: { off_by, last, next } }: { state: UsageStatistics }) {
    const t = useT();
    if (off_by) {
        return <Trans k="statistics:offBy" parts={{ name: <Mono>{OFF_BY[off_by]}</Mono> }} />;
    }
    if (!next) return null;
    if (!last) return t("statistics:first", { next: date(next) });
    const dates = { last: date(last.at), next: date(next) };
    return t(last.arrived ? "statistics:dates" : "statistics:notArrived", dates);
}
