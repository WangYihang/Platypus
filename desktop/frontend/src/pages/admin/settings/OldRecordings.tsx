import { useQuery } from "@tanstack/react-query";

import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { countOldRecordings } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useDebouncedValue } from "@/lib/useDebouncedValue";
import { useT } from "@/i18n";

// OldRecordings says, before a shorter time is saved, how many recordings it
// deletes. 0 days is for ever.
export default function OldRecordings({ chosen, saved }: { chosen: string; saved: string }) {
    const t = useT();
    const days = useDebouncedValue(Number(chosen), 300);
    const before = Number(saved);
    const shorter = Number.isInteger(days) && days > 0 && (before === 0 || days < before);
    const { data: count, error, refetch } = useQuery({
        queryKey: qk.oldRecordings(days),
        queryFn: () => countOldRecordings(days),
        enabled: shorter,
        staleTime: 0,
    });
    if (!shorter) return null;
    if (error) return <InlineError className="mt-2" error={error} onRetry={refetch} />;
    if (count === undefined) return null;
    return (
        <Alert tone={count > 0 ? "warning" : "info"} className="mt-2">
            {count > 0 ? t("admin:settings.oldRecordings.some", { count, days }) : t("admin:settings.oldRecordings.none", { count: days })}
        </Alert>
    );
}
