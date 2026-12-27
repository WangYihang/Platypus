import { Spinner } from "@/components/ui/spinner";
import { useT } from "@/i18n";

/** What a dialog shows until the install is a task. */
export function InstallingView() {
    const t = useT();
    return (
        <div role="status" className="flex flex-col items-center gap-2 p-5 text-sm text-text-muted">
            <Spinner className="size-6" />
            {t("plugins:install.running")}
        </div>
    );
}
