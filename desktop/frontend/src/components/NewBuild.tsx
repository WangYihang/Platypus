import { useState } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { reloadWould } from "@/lib/staleCode";
import { inDesktopApp } from "@/platform/desktop";
import { running, useTerminals } from "@/terminal/terminals";

// NewBuild offers to load the page again once the server that gave it runs
// another version or edition: a page that needs no new code would stay as it is
// for days. The pages of the desktop app are its own.
export default function NewBuild({ build }: { build: string }) {
    const t = useT();
    const [first] = useState(build);
    const terminals = useTerminals(running);
    const [cost, setCost] = useState<string>();
    if (build === first || inDesktopApp()) return null;
    const reload = () => window.location.reload();
    const ask = () => {
        const would = reloadWould(terminals);
        if (would) setCost(would);
        else reload();
    };
    return (
        <>
            <Button variant="ghost" size="xs" className="font-normal text-text-secondary" onClick={ask}>
                <StatusDot size={6} tone="info" />
                {t("common:status.newBuild")}
            </Button>
            <ConfirmDialog
                open={cost !== undefined}
                onOpenChange={(open) => !open && setCost(undefined)}
                title={t("common:newBuild.title")}
                description={t("common:newBuild.cost", { cost: cost ?? "" })}
                confirmLabel={t("common:missingPart.reload")}
                onConfirm={reload}
            />
        </>
    );
}
