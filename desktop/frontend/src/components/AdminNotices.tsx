import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { getServerBackup } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { useAccess } from "@/lib/useAccess";

const HOUR_MS = 3_600_000;

// AdminNotices is what the server wants its administrators to know, in the
// status bar of every page: that it is time for a backup.
export default function AdminNotices() {
    const t = useT();
    const { data } = useQuery({
        queryKey: qk.serverBackup(),
        queryFn: getServerBackup,
        enabled: useAccess().can("admin:settings"),
        refetchInterval: HOUR_MS,
        meta: NOT_OF_PAGE,
        retry: false,
    });
    if (!data?.overdue) return null;
    return (
        <Button asChild variant="ghost" size="xs" className="font-normal text-text-secondary">
            <Link to="/admin/server">
                <StatusDot size={6} tone="warning" />
                {t("common:status.backupDue")}
            </Link>
        </Button>
    );
}
