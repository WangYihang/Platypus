import { TriangleAlert, X } from "lucide-react";
import { useEffect } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { type TextKey, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { HostActPayload } from "@/lib/notify";
import { clockTime } from "@/lib/time";
import ShareBar, { Strip } from "@/share/ShareBar";

import { type ShellEntry, useTerminals } from "./terminals";

/** What stands above the terminal of a tab: who looks on or asks to type, and what others
 *  do to the host. shown is whether the user can see it. */
export default function ShellStrips({ shell, shown }: { shell: ShellEntry; shown: boolean }) {
    const t = useT();
    const { activate, closeActs } = useTerminals();
    const asks = shell.share?.guests.filter((g) => g.asks).map((g) => g.name).join("\n");
    useEffect(() => {
        if (shown || !asks) return;
        for (const name of asks.split("\n")) {
            toast(t("share:owner.asksHidden", { name, terminal: shell.label }), {
                id: `asks ${shell.id} ${name}`,
                action: { label: t("share:owner.show"), onClick: () => activate(shell.id) },
            });
        }
    }, [shown, asks, shell.id, shell.label, activate, t]);
    return (
        <>
            {shell.share && <ShareBar share={shell.share} onDone={() => activate(shell.id)} />}
            {shell.acts?.map((act, i) => (
                <Strip
                    key={`${act.at} ${act.action} ${act.target}`}
                    className="bg-warning-soft"
                    icon={<TriangleAlert className="text-warning" />}
                    buttons={i > 0 ? undefined : () => (
                        <Button size="icon-xs" variant="ghost" aria-label={t("share:actClose")} onClick={() => { closeActs(shell.id); activate(shell.id); }}>
                            <X className="size-3.5!" />
                        </Button>
                    )}
                >
                    <Act act={act} />
                </Strip>
            ))}
        </>
    );
}

const ACTS: Record<string, TextKey> = {
    restart_service: "share:act.restart_service",
    stop_service: "share:act.stop_service",
    restart_container: "share:act.restart_container",
    stop_container: "share:act.stop_container",
    delete_container: "share:act.delete_container",
    install_updates: "share:act.install_updates",
    restart_host: "share:act.restart_host",
    upgrade_agent: "share:act.upgrade_agent",
    stop_agent: "share:act.stop_agent",
    remove_host: "share:act.remove_host",
    archive_host: "share:act.archive_host",
};

/** Whether this version has words for it. */
export const knownAct = (action: string) => action in ACTS;

function Act({ act }: { act: HostActPayload }) {
    return (
        <Trans
            k={ACTS[act.action]!}
            values={{ time: clockTime(act.at) ?? "" }}
            parts={{ name: <strong className="font-medium">{act.username}</strong>, target: <span className="font-mono">{act.target}</span> }}
        />
    );
}
