import { RefreshCw } from "lucide-react";
import { useState } from "react";

import ConfirmDialog from "@/components/ConfirmDialog";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { type Build, buildOf, fullVersion } from "@/lib/build";
import { reloadWould } from "@/lib/staleCode";
import { inDesktopApp } from "@/platform/desktop";
import { running, useTerminals } from "@/terminal/terminals";

// NewBuild offers to load the page again once the server that gave it runs
// another version or edition: a page that needs no new code would stay as it is
// for days. The pages of the desktop app are its own.
export default function NewBuild({ build }: { build: Build }) {
    const t = useT();
    const [first] = useState(buildOf(build));
    const terminals = useTerminals(running);
    const [cost, setCost] = useState<string>();
    if (buildOf(build) === first || inDesktopApp()) return null;
    const reload = () => window.location.reload();
    const ask = () => {
        const would = reloadWould(terminals);
        if (would) setCost(would);
        else reload();
    };
    return (
        <>
            <Button variant="ghost" size="xs" className="font-normal text-text-secondary" onClick={ask}>
                <RefreshCw />
                <span className="max-md:hidden">{t("common:status.newBuild", { version: fullVersion(build) })}</span>{" "}
                <span className="text-text-primary underline underline-offset-2">{t("common:status.reload")}</span>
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
