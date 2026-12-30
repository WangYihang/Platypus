import type { Interpreter, ScriptHosts } from "@/lib/api";
import { useT } from "@/i18n";

/** How many hosts a script runs on now, and how many it leaves out. */
export default function HostCount({ count, interpreter }: { count?: ScriptHosts; interpreter: Interpreter }) {
    const t = useT();
    if (!count) return null;
    const others = interpreter === "powershell" ? "scripts:hosts.others" : "scripts:hosts.windows";
    return (
        <span data-testid="script-hosts">
            {t("scripts:hosts.now", { count: count.hosts })}
            {count.left_out > 0 && t("common:space") + t(others, { count: count.left_out })}
            {count.look_only > 0 && t("common:space") + t("scripts:hosts.lookOnly", { count: count.look_only })}
        </span>
    );
}
