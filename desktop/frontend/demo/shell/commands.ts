import type { Host } from "../world/host";
import type { Command, Commands } from "./command";
import { dockerCommands } from "./docker";
import { macCommands } from "./mac";
import { fileCommands } from "./files";
import { miscCommands } from "./misc";
import { networkCommands } from "./network";
import { packageCommands } from "./packages";
import { sed } from "./sed";
import { serviceCommands } from "./services";
import { systemCommands } from "./system";
import { textCommands } from "./text";

export const commands: Commands = { ...fileCommands, ...textCommands, sed, ...systemCommands, ...serviceCommands, ...dockerCommands, ...networkCommands, ...packageCommands, ...miscCommands };

/** What a Mac does not have. */
const LINUX_ONLY = new Set([...Object.keys(serviceCommands), ...Object.keys(dockerCommands), ...Object.keys(packageCommands), "free", "ip", "ss", "lsblk", "nproc", "htop"]);

/** The command of that name on this host. */
export function commandOf(host: Host, name: string): Command | undefined {
    if (!host.linux && Object.hasOwn(macCommands, name)) return macCommands[name];
    return Object.hasOwn(commands, name) && (host.linux || !LINUX_ONLY.has(name)) ? commands[name] : undefined;
}
export const namesOn = (host: Host) => [...new Set([...Object.keys(commands), ...(host.linux ? [] : Object.keys(macCommands))])].filter((n) => commandOf(host, n));
