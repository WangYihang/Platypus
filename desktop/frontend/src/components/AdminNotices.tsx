import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";

import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { edition } from "@edition/index";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { getNewVersion, getServerChecks } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { NOT_OF_PAGE } from "@/lib/refreshPage";
import { useAccess } from "@/lib/useAccess";

const HOUR_MS = 3_600_000;
const MINUTE_MS = 60_000;

// AdminNotices is what the server wants its administrators to know, in the
// status bar of every page: how many problems it has, and a new version. That
// it is well is not told: the green dot beside it is of the connection only.
export default function AdminNotices() {
    const t = useT();
    const options = { enabled: useAccess().can("admin:settings"), refetchInterval: HOUR_MS, meta: NOT_OF_PAGE, retry: false };
    const { data: release } = useQuery({ queryKey: qk.newVersion(), queryFn: getNewVersion, ...options });
    const { data: checks, isError } = useQuery({ queryKey: qk.serverChecks(), queryFn: getServerChecks, ...options, refetchInterval: MINUTE_MS });
    return (
        <>
            {isError ? (
                <Notice tone="neutral" text={t("common:status.notKnown")} />
            ) : (
                !!checks?.problems && (
                    <Notice
                        tone={checks.checks.some((c) => c.state === "problem") ? "danger" : "warning"}
                        text={<Trans k="common:status.problems" values={{ count: checks.problems }} parts={{ server: <span className="max-md:hidden" /> }} />}
                    />
                )
            )}
            {edition.Notices && <edition.Notices />}
            {release?.version && (
                <Notice
                    tone={release.security ? "danger" : "info"}
                    text={t(release.security ? "common:status.securityFix" : "common:status.newVersion", { version: release.version })}
                />
            )}
        </>
    );
}

function Notice({ tone, text }: { tone: "neutral" | "info" | "warning" | "danger"; text: ReactNode }) {
    return (
        <Button asChild variant="ghost" size="xs" className="font-normal text-text-secondary">
            <Link to="/admin/server">
                <StatusDot size={6} tone={tone} />
                <span>{text}</span>
            </Link>
        </Button>
    );
}
