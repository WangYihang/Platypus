import FormDialog from "@/components/FormDialog";
import { useT } from "@/i18n";
import type { LookOnlyHost } from "@/lib/lookOnly";

import LookOnlyOff from "./LookOnlyOff";
import LookOnlyRules from "./LookOnlyRules";

export default function LookOnlyDialog({ host, onClose }: { host: LookOnlyHost; onClose: () => void }) {
    const t = useT();
    return (
        <FormDialog open wide onOpenChange={(open) => !open && onClose()} title={t("lookOnly:title")} description={t("lookOnly:about")} data-testid="look-only-dialog">
            <LookOnlyRules os={host.os} />
            <LookOnlyOff host={host} />
        </FormDialog>
    );
}
