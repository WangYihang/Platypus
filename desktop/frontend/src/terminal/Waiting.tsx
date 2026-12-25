import StateSign from "@/components/StateSign";
import { useT } from "@/i18n";

/** Waiting covers a terminal, which has the keyboard already, until the host can start one. */
export default function Waiting() {
    const t = useT();
    return (
        <div role="status" className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-3 bg-main px-5 text-center text-sm">
            <p className="flex items-center gap-2 text-text-primary">
                <StateSign state="running" />
                {t("prepare:waiting.terminal")}
            </p>
            <p className="text-text-muted">{t("prepare:waiting.typed")}</p>
        </div>
    );
}
