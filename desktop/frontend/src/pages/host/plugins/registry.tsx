import type { ComponentType } from "react";
import { useSearchParams } from "react-router-dom";

import ConfigTab from "../ConfigTab";
import InfoTab from "../InfoTab";
import SystemLog from "../logs/SystemLog";
import ProcessesTab from "../ProcessesTab";
import SecurityTab from "../SecurityTab";
import TimelineTab from "../TimelineTab";
import type { HostViewKey } from "../views";
import AutostartView from "./sys-autostart/AutostartView";
import CredentialFilesView from "./sys-credential-files/CredentialFilesView";
import NetworkSecurityView from "./sys-net-security/NetworkSecurityView";
import HistoryActivity from "./sys-command-history/HistoryActivity";
import { CronJobs } from "./sys-cron-linux/CronJobs";
import { Filesystems } from "./sys-disk/Filesystems";
import DeveloperToolsView from "./sys-devtools/DeveloperToolsView";
import RepositoriesView from "./sys-git-repos/RepositoriesView";
import EnvActivity from "./sys-env/EnvActivity";
import FileIntegrityView from "./sys-files-read/FileIntegrityView";
import { FileCaps } from "./sys-file-caps-linux/FileCaps";
import { Firewall } from "./sys-firewall/Firewall";
import LoginsView from "./sys-logins/LoginsView";
import { Mounts } from "./sys-mounts/Mounts";
import NeighboursView from "./sys-neighbours/NeighboursView";
import { Network } from "./sys-net/Network";
import { Packages } from "./sys-pkg/Packages";
import PackageAuditView from "./sys-pkg-audit/PackageAuditView";
import { Services } from "./sys-services/Services";
import SSHView from "./sys-ssh-audit/SSHView";
import { Tasks } from "./sys-tasks-windows/Tasks";
import { Users } from "./sys-users/Users";
import { lazyPart } from "@/components/lazyPart";
import { systemOf } from "@/lib/hostSystem";
import { withTexts } from "@/i18n";

// The only view with charts, whose library is as large as all the others.
const PluginReport = lazyPart(withTexts(() => import("../PluginReport"), "pluginReport", "plugins"));
const DesktopTab = lazyPart(withTexts(() => import("../DesktopTab"), "desktop", "drop", "share", "tasks", "work"));
const SSHToolsTab = lazyPart(withTexts(() => import("../SSHToolsTab"), "activities", "sshTools"));
const PortForwardingTab = lazyPart(withTexts(() => import("../PortForwardingTab"), "tunnels"));
const UsageTab = lazyPart(withTexts(() => import("../UsageTab"), "host"));
const ReportsTab = lazyPart(withTexts(() => import("../ReportsTab"), "host", "plugins", "tasks"));
const ReachabilityView = lazyPart(withTexts(() => import("../ReachabilityView"), "hosts", "plugins", "tasks"));
// Large views that not every visit opens: not part of every page of a host.
export const loadFiles = withTexts(() => import("../FilesTab"), "drop", "files", "host", "transfers");
const FilesTab = lazyPart(loadFiles);
const PluginsTab = lazyPart(withTexts(() => import("../PluginsTab"), "host", "plugins"));
const DiskSpaceView = lazyPart(withTexts(() => import("../diskspace/DiskSpaceView"), "diskSpace", "host", "system"));
const LinuxServices = lazyPart(withTexts(() => import("./sys-systemd-linux/ServicesView"), "findings", "host", "inventory", "plugins", "problems", "security", "services", "system"));
const BackupsView = lazyPart(withTexts(() => import("./sys-files-read/BackupsView"), "backups", "findings", "host", "inventory", "plugins", "problems", "system"));
const VulnerabilitiesView = lazyPart(withTexts(() => import("./sys-pkg/VulnerabilitiesView"), "host", "inventory", "plugins", "problems", "security", "system", "vulnerabilities"));
const ContainersView = lazyPart(withTexts(() => import("./sys-containers/ContainersView"), "collected", "findings", "host", "inventory", "plugins", "security", "system"));
const HardwareView = lazyPart(withTexts(() => import("./sys-hardware/HardwareView"), "findings", "hardware", "host", "inventory", "logs", "plugins", "prepare", "security", "system"));

// PluginUIProps is what every host view receives. A view that needs the
// host itself reads HostContext.
export interface PluginUIProps {
    projectID: string;
    hostID: string;
    agentID: string;
    hostOS: string;
    // The view's plugin for the host's OS, "" for a view without one.
    pluginID: string;
    // The view is the one on screen; the others stay mounted and must not
    // poll.
    active: boolean;
}

/** Asks for the file browser while the page still asks for the host. */
export function prepareView(view: string) {
    // A failure shows when the view does.
    if (view === "files") loadFiles().catch(() => undefined);
}

/** The plugins of the host, or what one of them found. */
function PluginsView(props: PluginUIProps) {
    const report = useSearchParams()[0].get("report");
    return report ? <PluginReport projectID={props.projectID} agentID={props.agentID} pluginID={report} /> : <PluginsTab {...props} />;
}

// HOST_VIEW_COMPONENTS renders the views listed in ../views.
export const HOST_VIEW_COMPONENTS: Record<HostViewKey, ComponentType<PluginUIProps>> = {
    info: InfoTab,
    timeline: TimelineTab,
    usage: UsageTab,
    reports: ReportsTab,
    desktop: DesktopTab,
    "ssh-tools": SSHToolsTab,
    files: FilesTab,
    processes: ProcessesTab,
    services: (p) => (systemOf(p.hostOS).linux ? <LinuxServices {...p} /> : <Services {...p} />),
    packages: Packages,
    tasks: (p) => (systemOf(p.hostOS).linux ? <CronJobs {...p} /> : <Tasks {...p} />),
    users: Users,
    disks: Filesystems,
    "disk-space": DiskSpaceView,
    mounts: Mounts,
    reachability: ReachabilityView,
    "port-forwarding": PortForwardingTab,
    environment: EnvActivity,
    security: SecurityTab,
    ssh: SSHView,
    logins: LoginsView,
    autostart: AutostartView,
    containers: ContainersView,
    hardware: HardwareView,
    "developer-tools": DeveloperToolsView,
    repositories: RepositoriesView,
    backups: BackupsView,
    vulnerabilities: VulnerabilitiesView,
    "file-integrity": FileIntegrityView,
    "credential-files": CredentialFilesView,
    "network-security": NetworkSecurityView,
    neighbours: NeighboursView,
    "package-audit": PackageAuditView,
    network: Network,
    firewall: Firewall,
    "file-caps": FileCaps,
    config: ConfigTab,
    logs: SystemLog,
    history: HistoryActivity,
    plugins: PluginsView,
};
