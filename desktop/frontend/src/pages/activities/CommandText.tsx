import CopyBlock from "@/components/CopyBlock";
import type { ActivityItem } from "@/lib/api";
import { shellLine } from "@/lib/shellWord";
import { useT } from "@/i18n";

// The command in the metadata, which the server shortens if it is long.
function shortCommand({ meta }: ActivityItem): string | undefined {
    if (typeof meta !== "object" || typeof meta.command !== "string") return undefined;
    return shellLine(meta.command, Array.isArray(meta.args) ? meta.args.map(String) : []);
}

// CommandText is the command an event ran: all of it, or its start and why.
export default function CommandText({ item }: { item: ActivityItem }) {
    const t = useT();
    const command = item.full_command ?? shortCommand(item);
    if (!command && !item.full_command_hidden) return null;
    // What was searched for in logs is kept as commands are, and never shortened.
    const search = item.action === "logs.search";
    const label = t(search ? "activities:detail.searched" : "activities:detail.command");
    return (
        <section aria-label={label} className="grid gap-2 text-sm">
            <h3 className="text-text-secondary">{label}</h3>
            {command && (
                <div className="max-h-96 overflow-auto">
                    <CopyBlock text={command} />
                </div>
            )}
            {item.full_command_hidden && (
                <p className="text-text-secondary">
                    {t(search ? "activities:detail.searchedHidden" : "activities:detail.commandShortened", { permission: "inventory:history" })}
                </p>
            )}
        </section>
    );
}
