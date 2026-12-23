import { authJSON } from "../auth";
import type * as api from "./schema.gen";

// The usage statistics an administrator can choose to share, over
// /api/v1/admin/usage-statistics. Each call answers with the present state.

export type UsageStatistics = api.Statistics;

const PATH = "/api/v1/admin/usage-statistics";

export function getUsageStatistics(): Promise<UsageStatistics> {
    return authJSON(PATH);
}

export function shareUsageStatistics(share: boolean): Promise<UsageStatistics> {
    return authJSON(PATH, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ share }),
    });
}

/** Has the receiver delete what was sent. If sharing is on, there is a new
 *  number then. */
export function deleteUsageStatistics(): Promise<UsageStatistics> {
    return authJSON(PATH, { method: "DELETE" });
}
