import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import type { Host } from "@/lib/api";

import { useRules } from "./useRules";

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
