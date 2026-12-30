import { Suspense, useState } from "react";

import { lazyPart, withoutSpinner } from "@/components/lazyPart";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useT, withTexts } from "@/i18n";
import type { Host } from "@/lib/api";

const LookOnlyDialog = withoutSpinner(lazyPart(withTexts(() => import("./LookOnlyDialog"), "lookOnly")));

function useRules(host: Host) {
    const [open, setOpen] = useState(false);
    const dialog = open && (
        <Suspense fallback={null}>
            <LookOnlyDialog os={host.os} onClose={() => setOpen(false)} />
        </Suspense>
    );
    return { show: () => setOpen(true), dialog };
}

/** The mark beside the name of a host, which leads to what it means. */
export function LookOnlyMark({ host }: { host: Host }) {
    const t = useT();
    const { show, dialog } = useRules(host);
    return (
        <>
            <Button variant="ghost" onClick={show} title={t("common:lookOnly.hint")} className="h-auto p-0" data-testid="look-only-mark">
                <Badge tone="info">{t("common:lookOnly.mark")}</Badge>
            </Button>
            {dialog}
        </>
    );
}

// LookOnlyNote says why there is less to do on the page than on that of other hosts.
export default function LookOnlyNote({ host }: { host: Host }) {
    const t = useT();
    const { show, dialog } = useRules(host);
    return (
        <Alert
            tone="info"
            data-testid="look-only-note"
            action={
                <Button size="sm" variant="outline" onClick={show}>
                    {t("host:lookOnly.rules")}
                </Button>
            }
        >
            {t(host.os === "windows" ? "host:lookOnly.noteWindows" : "host:lookOnly.note")}
            {dialog}
        </Alert>
    );
}
