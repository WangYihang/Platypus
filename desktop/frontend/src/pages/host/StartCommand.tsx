import CopyBlock from "@/components/CopyBlock";
import type { StoppedAgent } from "@/lib/api";
import { useT } from "@/i18n";

/** How to start a stopped agent. */
export default function StartCommand({ stopped, windows }: { stopped: StoppedAgent; windows: boolean }) {
    const t = useT();
    return (
        <div className="grid min-w-0 gap-2">
            <p>
                {windows
                    ? t("host:stop.startWindows")
                    : stopped.run_as
                      ? t("host:stop.startAs", { user: stopped.run_as })
                      : t("host:stop.start")}
            </p>
            <CopyBlock text={stopped.start_command} />
        </div>
    );
}
