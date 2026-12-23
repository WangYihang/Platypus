import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// The usage statistics an administrator can choose to share, over
// /api/v1/admin/usage-statistics.

export type UsageStatistics = api.Statistics;

export function getUsageStatistics(): Promise<UsageStatistics> {
    return authJSON("/api/v1/admin/usage-statistics");
}
