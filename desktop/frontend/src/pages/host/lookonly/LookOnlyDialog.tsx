import FormDialog from "@/components/FormDialog";
import { useT } from "@/i18n";

import LookOnlyOff from "./LookOnlyOff";
import LookOnlyRules from "./LookOnlyRules";

export default function LookOnlyDialog({ os, onClose }: { os?: string; onClose: () => void }) {
    const t = useT();
    return (
        <FormDialog open wide onOpenChange={(open) => !open && onClose()} title={t("lookOnly:title")} description={t("lookOnly:about")} data-testid="look-only-dialog">
            <LookOnlyRules os={os} />
            <LookOnlyOff os={os} />
        </FormDialog>
    );
}
