// What the pages of a host do differently by its system. A page asks
// systemOf(host.os) for what it needs to know, never for the name of the
// system, so that all of it is said here. Which views a system has is in
// pages/host/views.ts.

export type HostOS = "linux" | "darwin" | "windows";

interface HostSystem {
    /** Its paths begin with a drive, "C:\", and nothing is above all drives. */
    drives: boolean;
    /** It has what Unix systems share: permissions such as rwxr-xr-x,
     *  accounts with numbers, a home and a shell, sudo, a load average,
     *  mounts and pseudo file systems. */
    posix: boolean;
    /** systemd, cron, /etc/fstab, pressure (PSI), and the processes behind
     *  ports. */
    linux: boolean;
    /** The usual home of a user. */
    home: (user: string) => string;
    /** Updates come from repositories, with lists, versions and keys that sign
     *  them. Windows asks Microsoft or a server of its own. */
    packageRepositories: boolean;
    /** The shells a terminal tries by default, as the server does
     *  (defaultShellChain in internal/operations/ops_terminal.go). */
    defaultShells: readonly string[];
    /** The shells to choose from. */
    shells: readonly string[];
    /** Whether the agent knows more of a process than its name, command line
     *  and memory. */
    processDetails: boolean;
    /** Examples of another shell, a directory and what writes to the log. */
    exampleShell: string;
    exampleDir: string;
    exampleLogSource: string;
}

const UNIX = {
    drives: false,
    posix: true,
    packageRepositories: true,
    processDetails: true,
    exampleShell: "/usr/bin/fish",
    exampleDir: "/path/to/dir",
    exampleLogSource: "ssh.service",
};

const SYSTEMS: Record<HostOS, HostSystem> = {
    linux: {
        ...UNIX,
        linux: true,
        home: (user) => (user === "root" ? "/root" : `/home/${user}`),
        defaultShells: ["/bin/bash", "/bin/sh"],
        shells: ["/bin/bash", "/bin/sh", "/bin/zsh"],
    },
    darwin: {
        ...UNIX,
        linux: false,
        home: (user) => (user === "root" ? "/var/root" : `/Users/${user}`),
        defaultShells: ["/bin/zsh", "/bin/bash", "/bin/sh"],
        shells: ["/bin/zsh", "/bin/bash", "/bin/sh"],
    },
    windows: {
        drives: true,
        posix: false,
        linux: false,
        home: (user) => `C:\\Users\\${user}`,
        packageRepositories: false,
        defaultShells: ["powershell.exe", "cmd.exe"],
        shells: ["powershell.exe", "pwsh.exe", "cmd.exe"],
        exampleShell: "C:\\Program Files\\Git\\bin\\bash.exe",
        exampleDir: "C:\\path\\to\\folder",
        exampleLogSource: "Microsoft-Windows-Ntfs", // i18n-ignore: a name
        processDetails: false,
    },
};

/** systemOf takes an agent's name of its system. An unknown one is taken for
 *  Linux, which most hosts run. */
export function systemOf(os: string | undefined): HostSystem {
    const name = (os ?? "").trim().toLowerCase();
    return Object.hasOwn(SYSTEMS, name) ? SYSTEMS[name as HostOS] : SYSTEMS.linux;
}
