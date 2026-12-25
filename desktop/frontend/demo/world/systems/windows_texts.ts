// What Windows writes itself is in its language: the event log, the rules of the firewall, a
// few tables. Most services have an English name everywhere.

export interface WindowsTexts {
    running: (service: string) => string;
    stopped: (service: string) => string;
    startType: (service: string, onDemand: boolean) => string;
    uptime: (seconds: number) => string;
    synchronized: (source: string) => string;
    installed: (update: string) => string;
    started: (time: string) => string;
    bootType: string;
    logStarted: string;
    dcom: string;
    /** The updates: of Defender, and the one of this month. */
    definitions: string;
    pending: string;
    firewall: (rule: string) => string;
    network: string;
    ipconfig: (ip: string, gateway: string) => string;
    date: (year: number, month: number, day: number, hour: number, minute: string) => string;
    levels: [error: string, warning: string, information: string];
}

export const ENGLISH: WindowsTexts = {
    running: (service) => `The ${service} service entered the running state.`,
    stopped: (service) => `The ${service} service entered the stopped state.`,
    startType: (service, onDemand) => `The start type of the ${service} service was changed from ${onDemand ? "auto start to demand start" : "demand start to auto start"}.`,
    uptime: (seconds) => `The system uptime is ${seconds} seconds.`,
    synchronized: (source) => `The time service is now synchronizing the system time with the time source ${source}.`,
    installed: (update) => `Installation Successful: Windows successfully installed the following update: ${update}`,
    started: (time) => `The operating system started at system time ${time}.`,
    bootType: "The boot type was 0x0.",
    logStarted: "The Event log service was started.",
    dcom: "The application-specific permission settings do not grant Local Activation permission for the COM Server application with CLSID {2593F8B9-4EAF-457C-B68A-50F6B8EA6B54} and APPID {15C20B67-12E7-4BB6-92BB-7AFF07997402} to the user NT AUTHORITY\\SYSTEM SID (S-1-5-18) from address LocalHost (Using LRPC) running in the application container Unavailable SID (Unavailable). This security permission can be modified using the Component Services administrative tool.",
    definitions: "Security Intelligence Update for Microsoft Defender Antivirus - KB2267602 (Current Channel (Broad))",
    pending: "2026-12 Cumulative Update for Microsoft server operating system version 21H2 for x64-based Systems (KB5133464)",
    firewall: (rule) => rule,
    network: "Ethernet",
    ipconfig: (ip, gateway) => `\nWindows IP Configuration\n\nEthernet adapter Ethernet:\n\n   IPv4 Address. . . . . . . . . . . : ${ip}\n   Subnet Mask . . . . . . . . . . . : 255.255.255.0\n   Default Gateway . . . . . . . . . : ${gateway}\n`,
    date: (year, month, day, hour, minute) => `${month}/${day}/${year} ${hour % 12 || 12}:${minute} ${hour < 12 ? "AM" : "PM"}`,
    levels: ["Error", "Warning", "Information"],
};
