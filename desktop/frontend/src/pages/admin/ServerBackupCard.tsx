import { useQuery } from "@tanstack/react-query";

import Card from "@/components/Card";
import DataList from "@/components/DataList";
import GuideLink from "@/components/GuideLink";
import InlineError from "@/components/InlineError";
import RelativeTime from "@/components/RelativeTime";
import { useT } from "@/i18n";
import { getServerBackup } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { qk } from "@/lib/queryKeys";

import WebBackup from "./WebBackup";

// A download of the backup below becomes the last backup when it ends.
const POLL_MS = 5_000;

// ServerBackupCard tells when the server was last backed up. That it is too
// long ago is a row of ServerChecks.
export default function ServerBackupCard() {
    const t = useT();
    const { data, error, refetch } = useQuery({ queryKey: qk.serverBackup(), queryFn: getServerBackup, refetchInterval: POLL_MS });
    const guide = <GuideLink guide="backup" />;
    return (
        <Card header={t("admin:backup.title")}>
            <InlineError error={error} what={t("admin:backup.failed")} onRetry={refetch} />
            {data && (
                <DataList
                    items={[
                        { label: t("admin:backup.last"), value: data.last_at ? <RelativeTime value={data.last_at} /> : t("admin:backup.never") },
                        ...(data.last_at ? [{ label: t("admin:backup.size"), value: formatBytes(data.bytes) }] : []),
                    ]}
                />
            )}
            <div className="mt-4 border-t border-border pt-4">
                <WebBackup guide={guide} />
            </div>
        </Card>
    );
}
