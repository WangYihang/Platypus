import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Cpu } from "lucide-react";

import StateView from "@/components/StateView";
import { Alert } from "@/components/ui/alert";
import ViewTabs from "@/components/ViewTabs";
import { type HardwarePart, type HardwareType, type HostAudit, hostHardware } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useTableState } from "@/lib/useTableState";

import { useHostContext } from "../../HostContext";
import type { PluginUIProps } from "../registry";
import AuditFindings, { AuditCoverage } from "../shared/AuditFindings";
import AuditHead from "../shared/AuditHead";
import { ShowFlagged } from "../shared/flags";
import { RedactionNotice } from "../shared/InventoryNotice";
import { BootHistory, RunningKernel } from "./Boots";
import { ArrayTable, DeviceTable, DiskTable, MemoryModules, MODULE_FILTERS, ModuleTable } from "./tables";
import KernelLog from "./KernelLog";
import Machine from "./Machine";
import { MODULE_FLAGS } from "./parts";
import { SmartNotice } from "./Smart";

type Tab = "machine" | "kernel";

const TABS: readonly { value: Tab; label: string }[] = [
    { value: "machine", label: "Machine" },
    { value: "kernel", label: "Kernel" },
];

const FACTS: readonly HardwareType[] = ["boot", "cpu", "memory", "node", "system"];

// HardwareView is the stored inventory of a host's hardware and kernel, and
// whether they are in order (#449). What happened to the kernel in the past
// comes from the login timeline and, live, from the journal.
export default function HardwareView(props: PluginUIProps) {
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
    if (!audit) return <StateView state="loading" what="the hardware" error={query.error} onRetry={query.refetch} />;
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
                collected={(res) => `${res.items} parts`}
            />
            {audit.collected ? (
                <>
                    <InContainer />
                    <AuditFindings
                        audit={audit}
                        more={(f) => <ShowFlagged finding={f} labels={MODULE_FLAGS} what="modules" show={showModules} />}
                    />
                    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
                        <ViewTabs value={tab} onChange={setTab} options={TABS} />
                        <RedactionNotice
                            redaction={facts.data?.redaction}
                            hidden="Serial numbers, module parameters and the kernel command line are hidden"
                        />
                    </div>
                    {facts.data ? (
                        <Parts {...props} tab={tab} audit={audit} facts={facts.data.items} modules={modules} />
                    ) : (
                        <StateView state="loading" what="the parts" error={facts.error} onRetry={facts.refetch} />
                    )}
                    <Coverage audit={audit} />
                </>
            ) : (
                <StateView
                    state="empty"
                    icon={<Cpu />}
                    title="The hardware was not collected yet"
                    description="It is read when the agent connects, on a schedule, and with “Collect now”."
                />
            )}
        </div>
    );
}

function InContainer() {
    const { host } = useHostContext();
    if (host.machine_type !== "container") return null;
    return <Alert>This host is a container: most of what is here is of the machine it runs on.</Alert>;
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
    return (
        <AuditCoverage audit={audit} counts={{}} one="part" many="parts" none="Everything that was found could be read.">
            What disks say about themselves (SMART) needs smartctl and root on the host. Not here: fans, the firmware of devices, and details
            that only a vendor’s driver has. Serial numbers and memory modules can only be read as root, and a virtual machine
            sees what its hypervisor shows. Arrays and the health of disks were tested with emulated disks only, not verified on a physical
            disk.
        </AuditCoverage>
    );
}
