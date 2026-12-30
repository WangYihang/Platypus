import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import type { Host } from "@/lib/api";

import { useRules } from "./useRules";

/** The mark beside the name of a host, which leads to what it means. */
export default function LookOnlyMark({ host }: { host: Host }) {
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
