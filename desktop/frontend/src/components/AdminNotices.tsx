import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { getNewVersion, getServerBackup } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { useAccess } from "@/lib/useAccess";

const HOUR_MS = 3_600_000;

// AdminNotices is what the server wants its administrators to know, in the
// status bar of every page: a new version, and that it is time for a backup.
export default function AdminNotices() {
    const t = useT();
    const options = { enabled: useAccess().can("admin:settings"), refetchInterval: HOUR_MS, meta: NOT_OF_PAGE, retry: false };
    const { data: release } = useQuery({ queryKey: qk.newVersion(), queryFn: getNewVersion, ...options });
    const { data: backup } = useQuery({ queryKey: qk.serverBackup(), queryFn: getServerBackup, ...options });
    return (
        <>
            {release?.version && (
                <Notice
                    tone={release.security ? "danger" : "info"}
                    text={t(release.security ? "common:status.securityFix" : "common:status.newVersion", { version: release.version })}
                />
            )}
            {backup?.overdue && <Notice tone="warning" text={t("common:status.backupDue")} />}
        </>
    );
}

function Notice({ tone, text }: { tone: "info" | "warning" | "danger"; text: string }) {
    return (
        <Button asChild variant="ghost" size="xs" className="font-normal text-text-secondary">
            <Link to="/admin/server">
                <StatusDot size={6} tone={tone} />
                {text}
            </Link>
        </Button>
    );
}
