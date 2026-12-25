// What differs by the operating system and is only a name. What a system is made of is in
// windows.ts and darwin.ts beside it, and for Linux in ../base.ts.

import type { HostOS } from "@/lib/hostSystem";

import { world } from "../current";

interface Kind {
    /** Who the agent runs as, and where the folders of the accounts are. */
    user: string;
    home: (account: string) => string;
    shell: string;
    login: string;
    /** What the shell wrote down, below the home. */
    history: string;
    /** Before each line; at is the folder, with ~ for the home. */
    prompt: (host: string, at: string) => string;
    network: string;
    loopback: string;
    /** The service or the process of Platypus. */
    agent: string;
    /** What the system itself needs, in MB. */
    memory: number;
}

const [GREEN, BLUE, PLAIN] = ["\x1b[1;32m", "\x1b[1;34m", "\x1b[0m"];

export const KINDS: Record<HostOS, Kind> = {
    linux: {
        user: "root", home: (a) => (a === "root" ? "/root" : `/home/${a}`), shell: "/bin/bash", login: "/bin/bash -l", history: ".bash_history",
        prompt: (host, at) => `${GREEN}root@${host}${PLAIN}:${BLUE}${at}${PLAIN}# `, network: "eth0", loopback: "lo", agent: "platypus-agent.service", memory: 310,
    },
    darwin: {
        user: "root", home: (a) => (a === "root" ? "/var/root" : `/Users/${a}`), shell: "/bin/zsh", login: "/bin/zsh -l", history: ".zsh_history",
        prompt: (host, at) => `root@${host} ${at} # `, network: "en0", loopback: "lo0", agent: "platypus-agent", memory: 3100,
    },
    windows: {
        user: "SYSTEM", home: (a) => (a === "SYSTEM" ? "/C:/Windows/System32/config/systemprofile" : `/C:/Users/${a}`), shell: "powershell.exe", login: "powershell.exe",
        history: "AppData/Roaming/Microsoft/Windows/PowerShell/PSReadLine/ConsoleHost_history.txt", prompt: (_, at) => `PS ${at}> `, get network() {
            return world.windows.network;
        },
        loopback: "Loopback Pseudo-Interface 1", agent: "platypus-agent", memory: 840,
    },
};
