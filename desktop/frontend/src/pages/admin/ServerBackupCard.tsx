import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";

import Card from "@/components/Card";
import DataList from "@/components/DataList";
import InlineError from "@/components/InlineError";
import RelativeTime from "@/components/RelativeTime";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { getServerBackup } from "@/lib/api";
import { BACKUP_DOCS_URL } from "@/lib/docsLinks";
import { formatBytes } from "@/lib/format";
import { qk } from "@/lib/queryKeys";

import WebBackup from "./WebBackup";

// A download of the backup below becomes the last backup when it ends.
const POLL_MS = 5_000;

// ServerBackupCard tells when the server was last backed up, and warns when
// that is too long ago.
export default function ServerBackupCard() {
    const t = useT();
    const { data, error, refetch } = useQuery({ queryKey: qk.serverBackup(), queryFn: getServerBackup, refetchInterval: POLL_MS });
    const guide = <a href={BACKUP_DOCS_URL} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2" />;
    return (
        <Card header={t("admin:backup.title")}>
            <InlineError error={error} what={t("admin:backup.failed")} onRetry={refetch} />
            {data && (
                <div className="flex flex-col gap-3">
                    {data.overdue && (
                        <Alert tone="warning">
                            <Trans
                                k={data.last_at ? "admin:backup.old" : "admin:backup.none"}
                                values={{ count: data.warn_days }}
                                parts={{ guide, settings: <Link to="/admin/settings" className="underline underline-offset-2" /> }}
                            />
                        </Alert>
                    )}
                    <DataList
                        items={[
                            { label: t("admin:backup.last"), value: data.last_at ? <RelativeTime value={data.last_at} /> : t("admin:backup.never") },
                            ...(data.last_at ? [{ label: t("admin:backup.size"), value: formatBytes(data.bytes) }] : []),
                        ]}
                    />
                </div>
            )}
            <div className="mt-4 border-t border-border pt-4">
                <WebBackup guide={guide} />
            </div>
        </Card>
    );
}
