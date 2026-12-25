import { useQuery } from "@tanstack/react-query";

import Card from "@/components/Card";
import DataList from "@/components/DataList";
import GuideLink from "@/components/GuideLink";
import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { type ServerStorage, getServerStorage } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { qk } from "@/lib/queryKeys";

const POLL_MS = 60_000;

// StorageCard is how much room the disks of the server have, and what takes it.
export default function StorageCard() {
    const t = useT();
    const { data, error, refetch } = useQuery({ queryKey: qk.serverStorage(), queryFn: getServerStorage, refetchInterval: POLL_MS });
    return (
        <Card header={t("admin:storage.title")}>
            <InlineError error={error} what={t("admin:storage.failed")} onRetry={refetch} />
            {data && <Storage storage={data} />}
        </Card>
    );
}

function Storage({ storage: { disks, parts } }: { storage: ServerStorage }) {
    const t = useT();
    return (
        <div className="flex flex-col gap-3">
            {disks.map((disk) => disk.level && (
                <Alert key={disk.path} tone={disk.level === "critical" ? "danger" : "warning"}>
                    <Trans
                        k="admin:storage.low"
                        values={{ path: disk.path, free: formatBytes(disk.free_bytes) }}
                        parts={{ guide: <GuideLink guide="diskFull" /> }}
                    />
                </Alert>
            ))}
            <DataList
                items={disks.map((disk) => ({
                    label: t("admin:storage.disk", { path: disk.path }),
                    value: t("admin:storage.free", { free: formatBytes(disk.free_bytes), total: formatBytes(disk.total_bytes) }),
                }))}
            />
            <h3 className="mt-2 text-sm font-medium text-text-primary">{t("admin:storage.parts")}</h3>
            <DataList items={parts.map((part) => ({ label: t(`admin:storage.part.${part.name}`), value: formatBytes(part.bytes) }))} />
        </div>
    );
}
