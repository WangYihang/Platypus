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
    if (!command) return null;
    return (
        <section aria-label={t("activities:detail.command")} className="grid gap-2 text-sm">
            <h3 className="text-text-secondary">{t("activities:detail.command")}</h3>
            <div className="max-h-96 overflow-auto">
                <CopyBlock text={command} />
            </div>
            {item.full_command_hidden && (
                <p className="text-text-secondary">{t("activities:detail.commandShortened", { permission: "inventory:history" })}</p>
            )}
        </section>
    );
}
