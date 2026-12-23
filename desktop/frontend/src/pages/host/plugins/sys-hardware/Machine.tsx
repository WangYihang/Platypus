import DataList from "@/components/DataList";
import Section from "@/components/Section";
import { Badge } from "@/components/ui/badge";
import type { HardwarePart, HostCPU, HostMemory, HostSystem } from "@/lib/api";
import { formatBytes } from "@/lib/format";

import { list, text } from "../shared/details";
import HiddenValue from "../shared/HiddenValue";
import { chassis, processors, weaknesses, words } from "./parts";
import { t, useT } from "@/i18n";

const value = (label: string, v?: string) => text(label, v && <HiddenValue value={v} why={t("system:shared.hidden.needs")} />);

// Machine is what the host is made of, in short.
export default function Machine({ facts }: { facts: HardwarePart[] }) {
    const t = useT();
    const system = facts.find((p) => p.system)?.system ?? {};
    const cpu = facts.find((p) => p.cpu)?.cpu ?? {};
    const memory = facts.find((p) => p.memory)?.memory ?? {};
    const nodes = facts.flatMap((p) => p.node ?? []);
    return (
        <Section title={t("system:hardware.machine.title")}>
            <DataList
                items={[
                    ...systemFacts(system),
                    ...cpuFacts(cpu),
                    ...memoryFacts(memory),
                    ...list(
                        t("system:hardware.machine.numa"),
                        nodes.map((n) => t("system:hardware.machine.node", { id: n.id, size: formatBytes(n.total_bytes), cpus: n.cpus || t("system:hardware.machine.noCPUs") })),
                    ),
                ]}
            />
        </Section>
    );
}

function systemFacts(s: HostSystem) {
    return [
        { label: t("system:hardware.machine.model"), value: words(s.vendor, s.product, s.version) ?? t("system:shared.notKnown") },
        ...text(t("system:hardware.machine.form"), chassis(s.chassis_type)),
        ...value(t("system:hardware.serial"), s.serial),
        ...value(t("system:hardware.machine.chassisSerial"), s.chassis_serial === s.serial ? undefined : s.chassis_serial),
        ...value("UUID", s.uuid),
        ...text(t("system:hardware.machine.board"), words(s.board_vendor, s.board, s.board_version)),
        ...value(t("system:hardware.machine.boardSerial"), s.board_serial),
        ...text(t("system:hardware.machine.firmware"), words(s.bios_vendor, s.bios_version, s.bios_date)),
    ];
}

function cpuFacts(c: HostCPU) {
    return [
        ...text(t("system:hardware.machine.processor"), c.model ?? c.vendor),
        ...text(t("system:hardware.machine.cores"), processors(c)),
        ...text(t("system:hardware.machine.microcode"), c.microcode),
        ...list(
            t("system:hardware.machine.weaknesses"),
            weaknesses(c).map((v) => (
                <span key={v.name}>
                    {v.open && (
                        <>
                            <Badge tone="warning">{t("system:hardware.machine.openWeakness")}</Badge>{" "}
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
        ...text(t("system:hardware.machine.memory"), m.total_bytes && formatBytes(m.total_bytes)),
        ...text(t("system:hardware.machine.swap"), m.swap_bytes ? formatBytes(m.swap_bytes) : t("system:shared.none")),
        {
            label: t("system:hardware.machine.memoryErrors"),
            value: m.errors_counted
                ? t("system:hardware.machine.errorCounts", { corrected: m.corrected_errors ?? 0, uncorrected: m.uncorrected_errors ?? 0 })
                : t("system:hardware.machine.errorsNotCounted"),
        },
    ];
}
