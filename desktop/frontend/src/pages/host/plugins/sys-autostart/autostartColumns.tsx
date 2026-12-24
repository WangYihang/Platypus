import type { ServerColumn } from "@/components/DataTable";
import { Badge } from "@/components/ui/badge";
import type { AutostartEntry, AutostartKind } from "@/lib/api";

import HiddenValue from "../shared/HiddenValue";
import { filterOptions, flagsColumn, labelled } from "../shared/flags";
import { locale, type T, type TextKey, useT, word } from "@/i18n";

const KINDS: Record<AutostartKind, TextKey> = {
    cron: "system:autostart.kinds.cron",
    at: "system:autostart.kinds.at",
    systemd: "system:autostart.kinds.systemd",
    init: "system:autostart.kinds.init",
    preload: "system:autostart.kinds.preload",
    shell: "system:autostart.kinds.shell",
    ssh: "system:autostart.kinds.ssh",
    desktop: "system:autostart.kinds.desktop",
    sudo: "system:autostart.kinds.sudo",
};

// The flags of the collector, in the order of internal/hostfacts/autostart/rules.go.
export const FLAGS: Record<string, TextKey> = {
    reverse_shell: "system:autostart.flags.reverseShell",
    writable_by_everyone: "system:autostart.flags.writableByEveryone",
    owned_by_other: "system:autostart.flags.ownedByOther",
    download_and_run: "system:autostart.flags.downloadAndRun",
    encoded_command: "system:autostart.flags.encodedCommand",
    runs_from_temp: "system:autostart.flags.runsFromTemp",
    preload: "system:autostart.flags.preload",
    sudo_all_without_password: "system:autostart.flags.sudoAllWithoutPassword",
    sudo_everyone: "system:autostart.flags.sudoEveryone",
    writable_by_group: "system:autostart.flags.writableByGroup",
    root_runs_from_home: "system:autostart.flags.rootRunsFromHome",
    hidden_path: "system:autostart.flags.hiddenPath",
    sudo_no_authentication: "system:autostart.flags.sudoNoAuthentication",
    sudo_command_without_password: "system:autostart.flags.sudoCommandWithoutPassword",
    sudo_negated_command: "system:autostart.flags.sudoNegatedCommand",
};

export const at = (e: Pick<AutostartEntry, "path" | "line">) => (e.line ? `${e.path}:${e.line}` : e.path);

const secondary = "text-text-secondary";

export function autostartColumns(t: T, users: readonly string[]): ServerColumn<AutostartEntry>[] {
    return [
        {
            id: "name",
            header: t("system:columns.name"),
            primary: true,
            cell: (e) => (
                <div className="min-w-40">
                    <div className="wrap-anywhere">
                        {e.name || "—"} {!e.enabled && <Badge>{t("system:autostart.off")}</Badge>}
                    </div>
                    <div className="font-mono text-xs font-normal wrap-anywhere text-text-muted">{at(e)}</div>
                </div>
            ),
        },
        {
            id: "kind",
            header: t("system:columns.kind"),
            phone: "left",
            className: secondary,
            filter: { options: filterOptions(labelled(KINDS)) },
            cell: (e) => (KINDS[e.kind] ? t(KINDS[e.kind]) : e.kind),
        },
        {
            id: "user",
            header: t("system:autostart.runsAs"),
            phone: "right",
            className: secondary,
            filter: { chip: t("system:columns.user"), single: true, mono: true, options: users.map((value) => ({ value })) },
            cell: (e) =>
                e.user ? (
                    <span className="font-mono wrap-anywhere" title={e.kind === "sudo" ? t("system:autostart.whoMaySudo") : undefined}>
                        {e.user}
                    </span>
                ) : (
                    t("system:autostart.eachUser")
                ),
        },
        {
            id: "starts",
            header: t("system:autostart.starts"),
            phone: "below",
            className: `min-w-32 whitespace-normal ${secondary}`,
            cell: (e) => (
                <>
                    {word("system:autostart.triggers", e.trigger)}
                    {e.at_unix ? <div className="text-xs">{new Date(e.at_unix * 1000).toLocaleString(locale())}</div> : null}
                    {e.schedule && <div className="line-clamp-2 font-mono text-xs wrap-anywhere">{e.schedule}</div>}
                </>
            ),
        },
        {
            id: "command",
            header: t("system:columns.command"),
            phone: "below",
            className: `min-w-48 text-xs whitespace-normal ${secondary}`,
            cell: (e) => <Command entry={e} />,
        },
        flagsColumn<AutostartEntry>(labelled(FLAGS)),
        {
            id: "scope",
            header: t("system:autostart.scope"),
            hidden: true,
            className: secondary,
            filter: {
                single: true,
                more: true,
                options: [
                    { value: "system", label: t("system:autostart.ofSystem") },
                    { value: "user", label: t("system:autostart.ownFiles") },
                ],
            },
            cell: (e) => t(e.scope === "user" ? "system:autostart.ofUser" : "system:autostart.ofSystem"),
        },
    ];
}

function Command({ entry: { commands } }: { entry: AutostartEntry }) {
    const t = useT();
    const [first, ...more] = commands;
    if (!first) return <span className="text-text-muted">{t("system:shared.notCollected")}</span>;
    return (
        <>
            <div className="line-clamp-3" title={first.directive}>
                <HiddenValue value={first.command} />
            </div>
            {more.length > 0 && <span className="text-text-muted">{t("system:shared.more", { n: more.length })}</span>}
        </>
    );
}
