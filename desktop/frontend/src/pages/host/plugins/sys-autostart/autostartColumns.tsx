import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { AutostartEntry, AutostartKind } from "@/lib/api";

import HiddenValue from "../shared/HiddenValue";
import { filterOptions, flagsColumn } from "../shared/flags";

export const KIND_LABEL: Record<AutostartKind, string> = {
    cron: "cron",
    at: "at job",
    systemd: "systemd",
    init: "Init script",
    preload: "Preloaded library",
    shell: "Shell startup file",
    ssh: "SSH rc file",
    desktop: "Desktop autostart",
    sudo: "sudo rule",
};

const TRIGGER_LABEL: Record<string, string> = {
    schedule: "On schedule",
    boot: "At boot",
    login: "At login",
    event: "On an event",
    once: "Once",
    program_start: "With every program",
    ssh_login: "At SSH login",
    desktop_login: "At desktop login",
    sudo: "With sudo",
    none: "Nothing starts it",
};

// The flags of the collector, in the order of internal/autostart/rules.go.
export const FLAG_LABEL: Record<string, string> = {
    reverse_shell: "Reverse shell",
    writable_by_everyone: "Anyone can write",
    owned_by_other: "Owned by another user",
    download_and_run: "Downloads and runs",
    encoded_command: "Encoded command",
    runs_from_temp: "Runs from temp",
    preload: "Preloads a library",
    sudo_all_without_password: "All, no password",
    sudo_everyone: "For everyone",
    writable_by_group: "A group can write",
    root_runs_from_home: "root runs from a home",
    hidden_path: "Hidden path",
    sudo_no_authentication: "Never asks for a password",
    sudo_command_without_password: "No password",
    sudo_negated_command: "Forbids single commands",
};

const triggerLabel = (trigger: string) => TRIGGER_LABEL[trigger] ?? trigger;

export const at = (e: Pick<AutostartEntry, "path" | "line">) => (e.line ? `${e.path}:${e.line}` : e.path);

const secondary = "text-text-secondary";

export function autostartColumns(users: readonly string[]): ServerColumn<AutostartEntry>[] {
    return [
        {
            id: "name",
            header: "Name",
            primary: true,
            cell: (e) => (
                <div className="min-w-40">
                    <div className="wrap-anywhere">
                        {e.name || "—"} {!e.enabled && <Badge>Off</Badge>}
                    </div>
                    <div className="font-mono text-xs font-normal wrap-anywhere text-text-muted">{at(e)}</div>
                </div>
            ),
        },
        {
            id: "kind",
            header: "Kind",
            phone: "left",
            className: secondary,
            filter: { options: filterOptions(KIND_LABEL) },
            cell: (e) => KIND_LABEL[e.kind] ?? e.kind,
        },
        {
            id: "user",
            header: "Runs as",
            phone: "right",
            className: secondary,
            filter: { chip: "User", single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (e) =>
                e.user ? (
                    <span className="font-mono wrap-anywhere" title={e.kind === "sudo" ? "Who may use sudo" : undefined}>
                        {e.user}
                    </span>
                ) : (
                    "Each user"
                ),
        },
        {
            id: "starts",
            header: "Starts",
            phone: "below",
            className: `min-w-32 whitespace-normal ${secondary}`,
            cell: (e) => (
                <>
                    {triggerLabel(e.trigger)}
                    {e.at_unix ? <div className="text-xs">{new Date(e.at_unix * 1000).toLocaleString()}</div> : null}
                    {e.schedule && <div className="line-clamp-2 font-mono text-xs wrap-anywhere">{e.schedule}</div>}
                </>
            ),
        },
        {
            id: "command",
            header: "Command",
            phone: "below",
            className: `min-w-48 text-xs whitespace-normal ${secondary}`,
            cell: (e) => <Command entry={e} />,
        },
        flagsColumn<AutostartEntry>(FLAG_LABEL),
        {
            id: "scope",
            header: "Scope",
            hidden: true,
            className: secondary,
            filter: {
                single: true,
                more: true,
                options: [
                    { value: "system", label: "System" },
                    { value: "user", label: "A user's own files" },
                ],
            },
            cell: (e) => (e.scope === "user" ? "User" : "System"),
        },
    ];
}

function Command({ entry: { commands } }: { entry: AutostartEntry }) {
    if (commands.length === 0) return <span className="text-text-muted">Not collected</span>;
    return (
        <>
            <div className="line-clamp-3" title={commands[0].directive}>
                <HiddenValue value={commands[0].command} />
            </div>
            {commands.length > 1 && <span className="text-text-muted">and {commands.length - 1} more</span>}
        </>
    );
}
