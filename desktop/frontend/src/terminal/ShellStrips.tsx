import { useEffect } from "react";
import { toast } from "sonner";

import { useT } from "@/i18n";
import ActStrips from "@/share/ActStrips";
import ShareBar from "@/share/ShareBar";

import LinkStrip from "./LinkStrip";
import OverStrip from "./OverStrip";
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
            {shell.over && <OverStrip shell={shell} over={shell.over} />}
            {shell.link && <LinkStrip key={shell.link.state} link={shell.link} onTake={() => activate(shell.id)} />}
            {shell.share && <ShareBar what="terminal" share={shell.share} onDone={() => activate(shell.id)} />}
            <ActStrips acts={shell.acts} onClose={() => { closeActs(shell.id); activate(shell.id); }} />
        </>
    );
}
