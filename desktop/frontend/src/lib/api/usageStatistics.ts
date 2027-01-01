import { authJSON } from "../auth";
import type * as api from "./schema.gen";

export type UsageStatistics = api.Statistics;

const PATH = "/api/v1/admin/usage-statistics";

export function getUsageStatistics(): Promise<UsageStatistics> {
    return authJSON<UsageStatistics>(PATH);
}

// Stores the answer for the whole server and returns what is so now.
export function shareUsageStatistics(share: boolean): Promise<UsageStatistics> {
    return authJSON<UsageStatistics>(PATH, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ share }),
    });
}
