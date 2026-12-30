import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

import { useRules } from "./useRules";

const WHAT = { windows: "lookOnly:windows.short", darwin: "lookOnly:logsMac" } as const;

/** What to know before a host is set to look only, in one sentence; the rest is behind the button. */
export default function LookOnlyWarning({ os }: { os?: string }) {
    const t = useT();
    const { show, dialog } = useRules({ os });
    return (
        <Alert
            tone="warning"
            data-testid="look-only-warning"
            action={
                <Button type="button" size="sm" variant="outline" onClick={show}>
                    {t("host:lookOnly.rules")}
                </Button>
            }
        >
            {t(WHAT[os as keyof typeof WHAT] ?? "lookOnly:logs")}
            {dialog}
        </Alert>
    );
}
