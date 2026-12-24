import type { AgentSupervisor } from "@/lib/api";

/** What deletes the files of an agent that could not do it, run by its user. */
export function cleanupCommand(os = ""): string {
    if (os === "windows") {
        const program = "$env:ProgramFiles\\Platypus";
        return `& "${program}\\platypus-agent.exe" --service remove; Remove-Item -Recurse -Force "${program}"`;
    }
    const files = ["~/.platypus/agent", "~/.platypus/proof.json"];
    const steps = ['pkill -u "$(id -u)" platypus-agent'];
    if (os === "linux") {
        steps.unshift("systemctl disable --now platypus-agent 2>/dev/null");
        files.push("/etc/cron.d/platypus-agent", "/etc/systemd/system/platypus-agent.service");
    }
    return [...steps, `rm -rf ${files.join(" ")}`].join("; ");
}

/** What keeps supervisor from starting the agent, or "" if there is no one command. */
export function supervisorCommand({ kind, name = "" }: AgentSupervisor): string {
    // The host sent the name: only one that needs no quotes goes into a command.
    if (!/^[\w@.:-]+$/.test(name) || name.startsWith("-")) return "";
    if (kind === "systemd") return `sudo systemctl disable --now ${name}`;
    if (kind === "systemd_user") return `systemctl --user disable --now ${name}`;
    return "";
}
