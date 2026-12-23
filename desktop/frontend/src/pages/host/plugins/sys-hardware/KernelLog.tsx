import Section from "@/components/Section";

import { SystemLog } from "../../logs/LogsTab";
import type { PluginUIProps } from "../registry";
import { useT } from "@/i18n";

const JOURNAL = "com.platypus.sys-journald-linux";

// KernelLog is what the kernel wrote to the journal, read from the host now:
// log lines are not stored on the server.
export default function KernelLog(props: PluginUIProps) {
    const t = useT();
    return (
        <Section title={t("system:log.kernel.title")} aside={t("system:log.kernel.aside")}>
            <SystemLog {...props} pluginID={JOURNAL} kernel />
        </Section>
    );
}
