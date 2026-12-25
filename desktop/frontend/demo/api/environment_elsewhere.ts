// The variables of Windows and macOS: both show them only of a few processes.

import type { HostEnvFile, HostEnvProcess } from "@/lib/api/hosts";

import { world } from "../world/current";
import type { Host } from "../world/host";

type Variables = Record<string, string>;

const BREW: Variables = { HOMEBREW_PREFIX: "/opt/homebrew", HOMEBREW_CELLAR: "/opt/homebrew/Cellar", HOMEBREW_REPOSITORY: "/opt/homebrew" };

const machine = (h: Host): Variables => ({
    ComSpec: "%SystemRoot%\\system32\\cmd.exe", DriverData: "C:\\Windows\\System32\\Drivers\\DriverData", NUMBER_OF_PROCESSORS: String(h.facts.cores), OS: "Windows_NT",
    Path: "%SystemRoot%\\system32;%SystemRoot%;%SystemRoot%\\System32\\Wbem;%SYSTEMROOT%\\System32\\WindowsPowerShell\\v1.0\\", PATHEXT: ".COM;.EXE;.BAT;.CMD;.VBS;.VBE;.JS;.JSE;.WSF;.WSH;.MSC", PROCESSOR_ARCHITECTURE: "AMD64",
    PSModulePath: "%ProgramFiles%\\WindowsPowerShell\\Modules;%SystemRoot%\\system32\\WindowsPowerShell\\v1.0\\Modules", TEMP: "%SystemRoot%\\TEMP", TMP: "%SystemRoot%\\TEMP", USERNAME: "SYSTEM", windir: "%SystemRoot%", ...h.role.variables,
});
const ofAgent = (h: Host): Variables =>
    h.os === "windows"
        ? { ALLUSERSPROFILE: "C:\\ProgramData", COMPUTERNAME: h.facts.name.toUpperCase(), OS: "Windows_NT", ProgramFiles: "C:\\Program Files", SystemRoot: "C:\\Windows", TEMP: "C:\\Windows\\TEMP", USERDOMAIN: "WORKGROUP", USERPROFILE: "C:\\Windows\\system32\\config\\systemprofile" }
        : { HOME: "/var/root", LOGNAME: "root", PATH: "/usr/bin:/bin:/usr/sbin:/sbin", SHELL: "/bin/sh", USER: "root" };

export function elsewhere(h: Host): { processes: HostEnvProcess[]; files: HostEnvFile[] } {
    const agent = h.processes().filter((p) => p.pid === h.agentPid);
    const processes = agent.map((p) => ({ pid: p.pid, ppid: p.ppid, uid: 0, user: p.user, name: p.name, cmdline: p.command.split(" "), started_at_unix: p.started, environment: ofAgent(h) }));
    const { account } = world.visitor;
    const files: HostEnvFile[] = h.os === "windows"
        ? [{ path: "registry:HKLM\\SYSTEM\\CurrentControlSet\\Control\\Session Manager\\Environment", kind: "system", user: "", variables: machine(h) }]
        : [{ path: `/Users/${account}/.zprofile`, kind: "shell", user: account, variables: BREW }];
    return { processes, files };
}
