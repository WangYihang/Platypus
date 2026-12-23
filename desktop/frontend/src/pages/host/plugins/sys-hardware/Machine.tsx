import DataList from "@/components/DataList";
import Section from "@/components/Section";
import { Badge } from "@/components/ui/badge";
import type { HardwarePart, HostCPU, HostMemory, HostSystem } from "@/lib/api";
import { formatBytes } from "@/lib/format";

import { list, text } from "../shared/details";
import HiddenValue from "../shared/HiddenValue";
import { chassis, processors, weaknesses, words } from "./parts";
import { t } from "@/i18n";

const value = (label: string, v?: string) => text(label, v && <HiddenValue value={v} why={t("system:shared.hidden.needs")} />);

// Machine is what the host is made of, in short.
export default function Machine({ facts }: { facts: HardwarePart[] }) {
    const system = facts.find((p) => p.system)?.system ?? {};
    const cpu = facts.find((p) => p.cpu)?.cpu ?? {};
    const memory = facts.find((p) => p.memory)?.memory ?? {};
    const nodes = facts.flatMap((p) => p.node ?? []);
    return (
        <Section title="Machine">
            <DataList
                items={[
                    ...systemFacts(system),
                    ...cpuFacts(cpu),
                    ...memoryFacts(memory),
                    ...list(
                        "NUMA nodes",
                        nodes.map((n) => `${n.id}: ${formatBytes(n.total_bytes)}, CPUs ${n.cpus || "none"}`),
                    ),
                ]}
            />
        </Section>
    );
}

function systemFacts(s: HostSystem) {
    return [
        { label: "Model", value: words(s.vendor, s.product, s.version) ?? "Not known" },
        ...text("Form", chassis(s.chassis_type)),
        ...value("Serial number", s.serial),
        ...value("Chassis serial", s.chassis_serial === s.serial ? undefined : s.chassis_serial),
        ...value("UUID", s.uuid),
        ...text("Board", words(s.board_vendor, s.board, s.board_version)),
        ...value("Board serial", s.board_serial),
        ...text("Firmware", words(s.bios_vendor, s.bios_version, s.bios_date)),
    ];
}

function cpuFacts(c: HostCPU) {
    return [
        ...text("Processor", c.model ?? c.vendor),
        ...text("Cores", processors(c)),
        ...text("Microcode", c.microcode),
        ...list(
            "Weaknesses",
            weaknesses(c).map((v) => (
                <span key={v.name}>
                    {v.open && (
                        <>
                            <Badge tone="warning">Open</Badge>{" "}
                        </>
                    )}
                    {v.name}: {v.state}
                </span>
            )),
        ),
    ];
}

function memoryFacts(m: HostMemory) {
    return [
        ...text("Memory", m.total_bytes && formatBytes(m.total_bytes)),
        ...text("Swap", m.swap_bytes ? formatBytes(m.swap_bytes) : "None"),
        {
            label: "Memory errors",
            value: m.errors_counted
                ? `${m.corrected_errors ?? 0} corrected, ${m.uncorrected_errors ?? 0} uncorrected since the start`
                : "Not counted: no ECC memory, or no driver for it",
        },
    ];
}
