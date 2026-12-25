// A Windows Server: the services, folders, tasks and events that each of them has.

import { clock } from "../clock";
import type { Talk } from "../contract";
import { world } from "../current";
import type { Host, Service, System } from "../host";
import { hash, hashOf } from "../random";
import { plant, withMeta } from "../spec";
import { DAY, GB, HOUR, KB, MB, OPENED } from "../time";
import { KINDS } from "./kinds";

const server = (build: string): System => ({ os: "windows", platform: "Microsoft Windows Server 2022 Standard", family: "Server", version: `10.0.${build} Build ${build}`, name: "Windows Server 2022 Standard", kernel: `10.0.${build} Build ${build}`, arch: "amd64" });
export const WINDOWS = server("20348.5873");
/** With the update of this month: Facts.patched. */
export const WINDOWS_PATCHED = server("20348.6004");

type Row = [name: string, display: string, starts: Service["starts"], command?: string, megabytes?: number, user?: string];

/** The setting of the file sharing, as Set-SmbServerConfiguration has it. */
export const SMB1 = "EnableSMB1Protocol";

/** Of the automatic logon, below Winlogon in the registry. */
export const PASSWORD = "DefaultPassword";

const SVCHOST = "C:\\Windows\\System32\\svchost.exe -k ";
const [LOCAL, NETWORK] = ["LOCAL SERVICE", "NETWORK SERVICE"];

/** Without a command it does not run. */
const SERVICES: Row[] = [
    ["AppIDSvc", "Application Identity", "manual"], ["Appinfo", "Application Information", "manual", `${SVCHOST}netsvcs -p -s Appinfo`, 9], ["AppXSvc", "AppX Deployment Service (AppXSVC)", "manual"],
    ["AudioSrv", "Windows Audio", "manual"], ["BFE", "Base Filtering Engine", "automatic", `${SVCHOST}LocalServiceNoNetworkFirewall -p -s BFE`, 21, LOCAL], ["BITS", "Background Intelligent Transfer Service", "manual"],
    ["CertPropSvc", "Certificate Propagation", "manual", `${SVCHOST}netsvcs -s CertPropSvc`, 7], ["CryptSvc", "Cryptographic Services", "automatic", `${SVCHOST}NetworkService -p -s CryptSvc`, 14, NETWORK],
    ["DcomLaunch", "DCOM Server Process Launcher", "automatic", `${SVCHOST}DcomLaunch -p`, 26], ["Dhcp", "DHCP Client", "automatic", `${SVCHOST}LocalServiceNetworkRestricted -p -s Dhcp`, 9, LOCAL],
    ["DiagTrack", "Connected User Experiences and Telemetry", "automatic", `${SVCHOST}utcsvc -p`, 31], ["Dnscache", "DNS Client", "automatic", `${SVCHOST}NetworkService -p -s Dnscache`, 13, NETWORK], ["DoSvc", "Delivery Optimization", "manual"],
    ["DPS", "Diagnostic Policy Service", "automatic", `${SVCHOST}LocalServiceNoNetwork -p -s DPS`, 28, LOCAL], ["EventLog", "Windows Event Log", "automatic", `${SVCHOST}LocalServiceNetworkRestricted -p -s EventLog`, 24, LOCAL],
    ["EventSystem", "COM+ Event System", "automatic", `${SVCHOST}LocalService -p -s EventSystem`, 8, LOCAL], ["gpsvc", "Group Policy Client", "automatic", `${SVCHOST}netsvcs -p -s gpsvc`, 15], ["IKEEXT", "IKE and AuthIP IPsec Keying Modules", "manual", `${SVCHOST}netsvcs -p -s IKEEXT`, 11],
    ["iphlpsvc", "IP Helper", "automatic", `${SVCHOST}NetSvcs -p -s iphlpsvc`, 12], ["KeyIso", "CNG Key Isolation", "manual"], ["LanmanServer", "Server", "automatic", `${SVCHOST}smbsvcs -p -s LanmanServer`, 13], ["LanmanWorkstation", "Workstation", "automatic", `${SVCHOST}NetworkService -p -s LanmanWorkstation`, 9, NETWORK],
    ["lmhosts", "TCP/IP NetBIOS Helper", "manual", `${SVCHOST}LocalServiceNetworkRestricted -p -s lmhosts`, 6, LOCAL], ["mpssvc", "Windows Defender Firewall", "automatic", `${SVCHOST}LocalServiceNoNetworkFirewall -p -s mpssvc`, 19, LOCAL], ["MSDTC", "Distributed Transaction Coordinator", "automatic", "C:\\Windows\\System32\\msdtc.exe", 11, NETWORK],
    ["msiserver", "Windows Installer", "manual"], ["Netlogon", "Netlogon", "manual"], ["NlaSvc", "Network Location Awareness", "automatic", `${SVCHOST}NetworkService -p -s NlaSvc`, 14, NETWORK], ["nsi", "Network Store Interface Service", "automatic", `${SVCHOST}LocalService -p -s nsi`, 7, LOCAL],
    ["PlugPlay", "Plug and Play", "manual"], ["Power", "Power", "automatic"], ["ProfSvc", "User Profile Service", "automatic", `${SVCHOST}netsvcs -p -s ProfSvc`, 12], ["RemoteRegistry", "Remote Registry", "disabled"], ["RpcEptMapper", "RPC Endpoint Mapper", "automatic", `${SVCHOST}RPCSS -p`, 16, NETWORK],
    ["SamSs", "Security Accounts Manager", "automatic", "C:\\Windows\\System32\\lsass.exe", 27], ["Schedule", "Task Scheduler", "automatic", `${SVCHOST}netsvcs -p -s Schedule`, 17], ["SENS", "System Event Notification Service", "automatic", `${SVCHOST}netsvcs -p -s SENS`, 7],
    ["Spooler", "Print Spooler", "automatic", "C:\\Windows\\System32\\spoolsv.exe", 18], ["sppsvc", "Software Protection", "automatic"], ["TermService", "Remote Desktop Services", "manual", `${SVCHOST}termsvcs -s TermService`, 38, NETWORK], ["TrustedInstaller", "Windows Modules Installer", "manual"],
    ["UsoSvc", "Update Orchestrator Service", "automatic", `${SVCHOST}netsvcs -p -s UsoSvc`, 19], ["VaultSvc", "Credential Manager", "manual"], ["VSS", "Volume Shadow Copy", "manual"], ["W32Time", "Windows Time", "automatic", `${SVCHOST}LocalService -s W32Time`, 8, LOCAL],
    ["Wcmsvc", "Windows Connection Manager", "automatic", `${SVCHOST}LocalServiceNetworkRestricted -p -s Wcmsvc`, 9, LOCAL], ["WinDefend", "Microsoft Defender Antivirus Service", "automatic", '"C:\\ProgramData\\Microsoft\\Windows Defender\\Platform\\MsMpEng.exe"', 268],
    ["Winmgmt", "Windows Management Instrumentation", "automatic", `${SVCHOST}netsvcs -p -s Winmgmt`, 33], ["WinRM", "Windows Remote Management (WS-Management)", "automatic", `${SVCHOST}NetworkService -p -s WinRM`, 15, NETWORK], ["wuauserv", "Windows Update", "manual"],
];
/** What waits for the network by itself; the rest comes with a role. */
const PORTS: Record<string, number[]> = { RpcEptMapper: [135], LanmanServer: [445], TermService: [3389], WinRM: [5985] };
const CPU: Record<string, number> = { WinDefend: 2.1, Winmgmt: 0.5, EventLog: 0.2, SamSs: 0.09, Schedule: 0.03, UsoSvc: 0.04 };

/** Processes that no service is; the services belong to the last one. */
function roots(h: Host) {
    // Most of them work for some seconds in a month.
    const all: [name: string, megabytes: number, cpu?: number][] = [["System", 0.2, 0.6], ["Registry", 71, 0.0004], ["smss.exe", 1.2], ["csrss.exe", 5.6, 0.002], ["wininit.exe", 7.1], ["winlogon.exe", 10], ["LogonUI.exe", 48, 0.0003], ["dwm.exe", 39, 0.0009], ["fontdrvhost.exe", 4.2], ["services.exe", 11, 0.009]];
    h.roots.push(...all.map(([name, megabytes, cpu = 0.00002], i) => ({
        pid: i === 0 ? 4 : h.newPid(h.facts.bootedAt), ppid: i === 0 ? 0 : 4, name, command: name.includes(".") ? `C:\\Windows\\System32\\${name}` : name, user: "SYSTEM", cpu: cpu * (0.7 + 0.7 * hash(h.seed, i, 41)), memory: megabytes * MB, started: h.facts.bootedAt + (i === 0 ? 0 : 3),
    })));
}

export function services(h: Host) {
    roots(h);
    for (const [name, description, starts, command, megabytes = 0, user = "SYSTEM"] of SERVICES) {
        h.add({ name, description, starts, ...(command ? { program: { command, user, cpu: CPU[name] ?? 0.0002 + 0.02 * hashOf(name) ** 3, memory: megabytes * MB, threads: 4 + (name.length % 9) } } : { state: "inactive" as const }), ports: PORTS[name]?.map((port) => ({ port })) });
    }
    h.settings.set(SMB1, h.facts.smb1 ? "True" : "False");
    if (h.facts.autologon) for (const [name, value] of [["AutoAdminLogon", "1"], ["DefaultUserName", h.facts.autologon], [PASSWORD, "not-a-real-password"]] as const) h.settings.set(name, value);
    h.add({ name: KINDS.windows.agent, description: "Platypus agent", starts: "automatic", program: { command: '"C:\\Program Files\\Platypus\\platypus-agent.exe" run', user: "SYSTEM", cpu: 0.3, memory: 41 * MB, threads: 13 } });
    events(h);
}

const UPDATER = "Microsoft-Windows-WindowsUpdateClient";

const ntp = ({ project: { network: { dns, ntp: server = dns } } }: Host) => `${server} (ntp.m|0x9|0.0.0.0:123->${server}:123)`;

/** What the system writes into its event log while it runs. */
export const TALKS: Talk[] = [
    { by: "EventLog", source: "EventLog", every: DAY, after: 11 * HOUR, steady: true, say: ({ at, host }) => world.windows.uptime(at - host.facts.bootedAt) },
    { by: "DcomLaunch", source: "Microsoft-Windows-DistributedCOM", every: 7 * HOUR, steady: true, priority: 4, say: () => world.windows.dcom },
    { by: "W32Time", source: "Microsoft-Windows-Time-Service", every: 17 * HOUR, steady: true, say: ({ host }) => world.windows.synchronized(ntp(host)) },
    { by: "UsoSvc", source: UPDATER, every: 13 * HOUR, steady: true, say: () => world.windows.installed(world.windows.definitions) },
    { by: "Schedule", source: "Service Control Manager", every: 3 * HOUR, steady: true, say: ({ pick }) => world.windows.startType("Background Intelligent Transfer Service", pick(1) < 0.5) },
];

/** The log reaches back to the last start. */
function events(h: Host) {
    const boot = h.facts.bootedAt;
    if (h.facts.patched) h.log(UPDATER, world.windows.installed(world.windows.pending), 6, boot - 1311);
    h.log("Microsoft-Windows-Kernel-General", world.windows.started(new Date(boot * 1000).toISOString().replace(/\.\d+Z$/, ".500000000Z")), 6, boot);
    h.log("Microsoft-Windows-Kernel-Boot", world.windows.bootType, 6, boot);
    h.log("EventLog", world.windows.logStarted, 6, boot + 9);
}

const dll = (h: Host, name: string, megabytes: number) => megabytes * MB * (0.98 + 0.04 * hash(h.seed, name.length));

export function files(h: Host) {
    const profile = { Desktop: {}, Documents: {}, Downloads: {}, "NTUSER.DAT": 1.3 * MB };
    const visitor = world.visitor.account;
    plant(h.files, "/C:", {
        "$Recycle.Bin": {}, "pagefile.sys": withMeta({ at: h.facts.bootedAt }, 1.9 * GB), PerfLogs: {},
        "Program Files": { "Common Files": { "microsoft shared": { "shared.dll": 74 * MB } }, "Internet Explorer": { "iexplore.exe": 0.8 * MB }, Platypus: { "platypus-agent.exe": 25.1 * MB }, "Windows Defender": { "MpCmdRun.exe": 1.6 * MB, "MsMpEng.exe": 0.13 * MB }, WindowsPowerShell: { Modules: {} } },
        "Program Files (x86)": { Microsoft: { Edge: { Application: { "msedge.exe": 4.4 * MB, "msedge.dll": 268 * MB } } } },
        ProgramData: { Microsoft: { "Windows Defender": { "Definition Updates": withMeta({ days: 0 }, { "mpavbase.vdm": 118 * MB, "mpasbase.vdm": 71 * MB }) } }, "Package Cache": { "vc_redist.x64.exe": 24.4 * MB } },
        Users: { Administrator: withMeta({ owner: "Administrator" }, profile), Public: { Documents: {} }, [visitor]: withMeta({ owner: visitor, days: 21 }, profile) },
        Windows: {
            System32: {
                "cmd.exe": 0.28 * MB, "kernel32.dll": 0.75 * MB, "ntoskrnl.exe": dll(h, "kernel", 10.4), "shell32.dll": 7.5 * MB, "services.exe": 0.7 * MB, "svchost.exe": 0.06 * MB, config: { SYSTEM: 14.5 * MB, SOFTWARE: 84 * MB, SAM: 64 * KB, SECURITY: 64 * KB, systemprofile: {} },
                drivers: { etc: { hosts: "# Copyright (c) 1993-2009 Microsoft Corp.\r\n#\r\n# This is a sample HOSTS file used by Microsoft TCP/IP for Windows.\r\n" }, "tcpip.sys": 3.1 * MB, "srv.sys": 0.45 * MB }, DriverStore: { "FileRepository.cab": 1.7 * GB },
                "WindowsPowerShell": { "v1.0": { "powershell.exe": 0.44 * MB } }, "winevt": { Logs: withMeta({ days: 0 }, { "Application.evtx": 20 * MB, "Security.evtx": 20 * MB, "System.evtx": 11 * MB }) }, "other.cab": 2.6 * GB,
            },
            SoftwareDistribution: { Download: withMeta({ days: 1 }, { "definitions.cab": 143 * MB }) }, Temp: withMeta({ days: 2 }, { "MpSigStub.log": 0.3 * MB }), WinSxS: { "components.cab": 6.9 * GB }, Installer: { "patches.msp": 0.7 * GB }, "explorer.exe": 4.9 * MB, "win.ini": "; for 16-bit app support\r\n[fonts]\r\n[extensions]\r\n",
        },
    });
}

export interface ScheduledTask {
    name: string;
    path: string;
    /** Each day at that time by the clock of the place, or when something happens. */
    at?: string;
    trigger?: string;
    execute: string;
    arguments?: string;
    user?: string;
    disabled?: boolean;
}

const FOLDER = "\\Microsoft\\Windows\\";
const TASKS: ScheduledTask[] = [
    { name: "ScheduledDefrag", path: `${FOLDER}Defrag\\`, trigger: "", execute: "%windir%\\system32\\defrag.exe", arguments: "-c -h -k -g -$" },
    { name: "Scheduled Start", path: `${FOLDER}WindowsUpdate\\`, at: "09:41:12", trigger: "MSFT_TaskTimeTrigger", execute: "C:\\Windows\\system32\\sc.exe", arguments: "start wuauserv" },
    { name: "Schedule Scan", path: `${FOLDER}UpdateOrchestrator\\`, at: "03:12:00", trigger: "MSFT_TaskTimeTrigger", execute: "%systemroot%\\system32\\usoclient.exe", arguments: "StartScan" },
    { name: "Windows Defender Scheduled Scan", path: `${FOLDER}Windows Defender\\`, at: "02:07:31", execute: "C:\\ProgramData\\Microsoft\\Windows Defender\\Platform\\MpCmdRun.exe", arguments: "Scan -ScheduleJob -ScanTrigger 55 -IdleScheduledJob" },
    { name: "Windows Defender Cache Maintenance", path: `${FOLDER}Windows Defender\\`, trigger: "", execute: "C:\\ProgramData\\Microsoft\\Windows Defender\\Platform\\MpCmdRun.exe", arguments: "-IdleTask -TaskName WdCacheMaintenance" },
    { name: "SynchronizeTime", path: `${FOLDER}Time Synchronization\\`, trigger: "MSFT_TaskWeeklyTrigger", execute: "%windir%\\system32\\sc.exe", arguments: "start w32time task_started", user: LOCAL },
    { name: "StartComponentCleanup", path: `${FOLDER}Servicing\\`, trigger: "", execute: "<CimInstance>" },
    { name: "SilentCleanup", path: `${FOLDER}DiskCleanup\\`, trigger: "", execute: "%windir%\\system32\\cleanmgr.exe", arguments: "/autoclean /d %systemdrive%", user: "Users" },
    { name: "Consolidator", path: `${FOLDER}Customer Experience Improvement Program\\`, trigger: "MSFT_TaskTimeTrigger", execute: "%SystemRoot%\\System32\\wsqmcons.exe", disabled: true },
    { name: "ServerManager", path: `${FOLDER}Server Manager\\`, trigger: "MSFT_TaskLogonTrigger", execute: "%windir%\\system32\\ServerManagerLauncher.exe", user: "Administrators" },
];
/** Its tasks, those of the role first, with the last and the next run. */
export function tasksOf(h: Host) {
    return [...(h.role.tasks ?? []), ...TASKS].map((t) => {
        const today = t.at ? clock(0, t.at, h.facts.place.timezone) : 0;
        const [last, next] = today > OPENED ? [today - DAY, today] : [today, today + DAY];
        return { trigger: t.trigger ?? "MSFT_TaskDailyTrigger", user: "SYSTEM", ...t, ...(t.at && { last, next }) };
    });
}

/** The update of this month: it waits, or it is installed. */
export const pendingOn = (h: Host) => (h.facts.patched ? undefined : { title: world.windows.pending, kb: MONTHLY });
const MONTHLY = "KB5133464";
/** The last ones that were installed. */
export const hotfixes = (h: Host): [string, string][] => [...(h.facts.patched ? [[MONTHLY, "Security Update"] as [string, string]] : []), ["KB5136487", "Security Update"], ["KB5134643", "Security Update"], ["KB5008882", "Update"]];

/** What the list of programs has on each of them: the name, the version and where that is from. */
export const PACKAGES: [name: string, version: string, from: string, next?: string][] = [
    ["Microsoft Edge", "158.0.4370.61", "Programs"], ["Microsoft Edge WebView2 Runtime", "158.0.4370.61", "Programs"], ["Microsoft Visual C++ 2015-2022 Redistributable (x64) - 14.44.35211", "14.44.35211.0", "Programs"], ["Microsoft Visual C++ 2022 X64 Minimum Runtime - 14.44.35211", "14.44.35211", "msi"],
    ["Microsoft Visual C++ 2022 X64 Additional Runtime - 14.44.35211", "14.44.35211", "msi"], ["7-Zip 25.00 (x64)", "25.00", "Programs", "25.01"], ["Notepad++ (64-bit x64)", "8.8.5", "Programs", "8.8.8"], ["Update for Windows Server 2022 for x64-based Systems (KB5136487)", "", "msu"],
];

export const users = (h: Host) => {
    const { account: name, fullName } = world.visitor;
    const people = [{ name, fullName }, ...(h.role.users ?? [])];
    return {
        users: [
            { username: "Administrator", isLocked: false }, ...people.map((p) => ({ username: p.name, fullName: p.fullName, isLocked: false })),
            ...["DefaultAccount", "Guest", "WDAGUtilityAccount"].map((username) => ({ username, isLocked: true, isSystem: true })),
        ],
        groups: [
            ["Administrators", ["Administrator", name]], ["Backup Operators", []], ["Guests", ["Guest"]], ["Remote Desktop Users", (h.role.users ?? []).map((u) => u.name)], ["System Managed Accounts Group", ["DefaultAccount"]], ["Users", people.map((p) => p.name)],
        ] as [string, string[]][],
    };
};
