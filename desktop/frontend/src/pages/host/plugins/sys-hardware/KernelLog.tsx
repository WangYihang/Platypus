import Section from "@/components/Section";

import { SystemLog } from "../../logs/LogsTab";
import type { PluginUIProps } from "../registry";

const JOURNAL = "com.platypus.sys-journald-linux";

// KernelLog is what the kernel wrote to the journal, read from the host now:
// log lines are not stored on the server.
export default function KernelLog(props: PluginUIProps) {
    return (
        <Section title="Kernel log" aside="Warnings and errors, unless you filter by priority. Read from the host now">
            <SystemLog {...props} pluginID={JOURNAL} kernel />
        </Section>
    );
}
