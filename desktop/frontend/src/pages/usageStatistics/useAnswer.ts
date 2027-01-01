import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { useT } from "@/i18n";
import { getUsageStatistics, shareUsageStatistics } from "@/lib/api/usageStatistics";
import { humanizeError } from "@/lib/humanizeError";
import { qk } from "@/lib/queryKeys";

/** What this server shares. */
export const useUsageStatistics = () => useQuery({ queryKey: qk.usageStatistics(), queryFn: getUsageStatistics, retry: false });

/** Stores what an administrator answers. position is where to say that it failed. */
export function useAnswer(position?: "top-center") {
    const t = useT();
    const client = useQueryClient();
    return useMutation({
        mutationFn: shareUsageStatistics,
        onSuccess: (now) => client.setQueryData(qk.usageStatistics(), now),
        onError: (e) => toast.error(t("statistics:notSaved", { error: humanizeError(e) }), { position }),
    });
}
