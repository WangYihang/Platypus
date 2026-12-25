import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import { formatBytes } from "@/lib/format";
import { useAccess } from "@/lib/useAccess";
import { useServerPing } from "@/lib/useServerPing";

// CannotSaveNotice is above every page while the server cannot store anything.
// Whoever manages the server learns what to do, others what it means for them.
export default function CannotSaveNotice() {
    const t = useT();
    const manages = useAccess().can("admin:settings");
    const { data, isError } = useServerPing();
    const why = isError ? undefined : data?.cannotSave;
    if (!why) return null;
    const full = why.problem === "disk_full";
    return (
        <div className="shrink-0 px-4 pt-3 md:px-8">
            <Alert tone="danger" title={t(full ? "common:cannotSave.diskFull" : "common:cannotSave.notWritable")}>
                {!manages ? (
                    <p>{t("common:cannotSave.forOthers")}</p>
                ) : (
                    <>
                        {why.free_bytes !== undefined && (
                            <p>{t("common:cannotSave.free", { free: formatBytes(why.free_bytes), total: formatBytes(why.total_bytes ?? 0) })}</p>
                        )}
                        <p>{t("common:cannotSave.effect")}</p>
                        <p>{t(full ? "common:cannotSave.makeRoom" : "common:cannotSave.checkDatabase")}</p>
                    </>
                )}
            </Alert>
        </div>
    );
}
