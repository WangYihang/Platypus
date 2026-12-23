import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Cpu } from "lucide-react";

import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import ViewTabs from "@/components/ViewTabs";
import { useT } from "@/i18n";
import { type HardwarePart, type HardwareType, type HostAudit, hostHardware } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import { ShowFlagged, labelled } from "../shared/flags";
import { RedactionNotice } from "../shared/InventoryNotice";
import { BootHistory, RunningKernel } from "./Boots";
import { ArrayTable, DeviceTable, DiskTable, MemoryModules, MODULE_FILTERS, ModuleTable } from "./tables";
import KernelLog from "./KernelLog";
import Machine from "./Machine";
import { MODULE_FLAGS } from "./parts";
import { SmartNotice } from "./Smart";

type Tab = "machine" | "kernel";

const FACTS: readonly HardwareType[] = ["boot", "cpu", "memory", "node", "system"];

// HardwareView is the stored inventory of a host's hardware and kernel, and
// whether they are in order (#449). What happened to the kernel in the past
// comes from the login timeline and, live, from the journal.
export default function HardwareView(props: PluginUIProps) {
    const t = useT();
    const { projectID, hostID, active } = props;
    const key = qk.hostHardware(projectID, hostID);
    const query = useQuery({ queryKey: key, queryFn: () => hostHardware.get(projectID, hostID), enabled: active });
    const facts = useQuery({
        queryKey: [...key, "facts"],
        queryFn: () => hostHardware.list(projectID, hostID, { type: FACTS }),
        enabled: active,
    });
    const [tab, setTab] = useState<Tab>("machine");
    const modules = useTableState(MODULE_FILTERS, undefined, "module");
    const audit = query.data;
    if (!audit) return <StateView state="loading" what={t("system:hardware.these")} error={query.error} onRetry={query.refetch} />;
    const showModules = (flag: string) => {
        setTab("kernel");
        modules.setFilter("flags", [flag]);
    };
    return (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-7">
            <AuditHead
                projectID={projectID}
                hostID={hostID}
                active={active}
                kind="hardware"
                audit={audit}
                query={query}
                queryKey={key}
                collect={() => hostHardware.refresh(projectID, hostID)}
                collected={(res) => t("system:hardware.collected", { count: res.items })}
            />
            {audit.collected ? (
                <>
                    <InContainer />
                    <AuditFindings
                        audit={audit}
                        more={(f) => <ShowFlagged finding={f} labels={labelled(MODULE_FLAGS)} noun="module" show={showModules} />}
                    />
                    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
                        <ViewTabs
                            value={tab}
                            onChange={setTab}
                            options={[
                                { value: "machine", label: t("system:hardware.machine.title") },
                                { value: "kernel", label: t("system:hardware.kernel.title") },
                            ]}
                        />
                        <RedactionNotice
                            redaction={facts.data?.redaction}
                            hidden={t("system:hardware.hidden")}
                        />
                    </div>
                    {facts.data ? (
                        <Parts {...props} tab={tab} audit={audit} facts={facts.data.items} modules={modules} />
                    ) : (
                        <StateView state="loading" what={t("system:hardware.parts")} error={facts.error} onRetry={facts.refetch} />
                    )}
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<Cpu />}
                    title={t("system:hardware.notCollected")}
                    description={t("system:hardware.hint")}
                />
            )}
        </div>
    );
}

function InContainer() {
    const t = useT();
    const { host } = useHostContext();
    if (host.machine_type !== "container") return null;
    return <Alert>{t("system:hardware.inContainer")}</Alert>;
}

function Parts({
    tab,
    audit,
    facts,
    modules,
    ...props
}: PluginUIProps & { tab: Tab; audit: HostAudit; facts: HardwarePart[]; modules: Parameters<typeof ModuleTable>[0]["state"] }) {
    const table = { projectID: props.projectID, hostID: props.hostID, active: props.active, types: audit.types };
    if (tab === "machine") {
        return (
            <>
                <Machine facts={facts} />
                <MemoryModules {...table} />
                <ArrayTable {...table} />
                <SmartNotice {...table} />
                <DiskTable {...table} />
                <DeviceTable {...table} />
            </>
        );
    }
    return (
        <>
            <RunningKernel boot={facts.find((p) => p.boot)?.boot} />
            <BootHistory projectID={props.projectID} hostID={props.hostID} active={props.active} />
            <KernelLog {...props} />
            <ModuleTable {...table} state={modules} />
        </>
    );
}

function Coverage({ audit }: { audit: HostAudit }) {
    const t = useT();
    return (
        <AuditCoverage audit={audit} counts={{}} of="part">
            {t("system:hardware.coverage")}
        </AuditCoverage>
    );
}
