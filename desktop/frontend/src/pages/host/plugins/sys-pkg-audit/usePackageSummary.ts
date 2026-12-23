import { useQuery } from "@tanstack/react-query";

import { packageAudit } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import type { PluginUIProps } from "../registry";

// The types that are not in a table of their own.
const SUMMARY = { type: ["updates", "automatic_updates", "restart", "patch", "file_check"], limit: 200 };

export const usePackageSummary = ({ projectID, hostID, active }: Pick<PluginUIProps, "projectID" | "hostID" | "active">) =>
    useQuery({
        // Below the head's key, so collecting reloads it.
        queryKey: [...qk.hostPackageAudit(projectID, hostID), "summary"],
        queryFn: () => packageAudit.list(projectID, hostID, SUMMARY),
        enabled: active,
    });
