import type { Host } from "../world/host";
import { complete } from "./complete";
import { PowerShell } from "./powershell";
import { type Screen, Shell } from "./shell";

/** The shell that a host has. */
export const openShell = (host: Host, screen: Screen): Shell | PowerShell => (host.os === "windows" ? new PowerShell(host, screen) : new Shell(host, screen));

export const completeIn = (shell: Shell | PowerShell, line: string) => (shell instanceof PowerShell ? shell.complete(line) : complete(shell, line));
