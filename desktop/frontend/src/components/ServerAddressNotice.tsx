import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { humanizeError } from "@/lib/humanizeError";
import { usePreference } from "@/lib/preferences";
import { useServerAddresses } from "@/lib/queries/serverAddresses";

// ServerAddressNotice asks an administrator who reaches the server by an
// address that it does not know whether it has changed.
export default function ServerAddressNotice() {
    const t = useT();
    const [ignored, setIgnored] = usePreference("ui.otherServerAddresses");
    const { known, missing, use } = useServerAddresses();
    const change = useMutation({
        mutationFn: use,
        onSuccess: (address) => toast.success(t("layout:address.used", { address })),
        onError: (e) => toast.error(humanizeError(e)),
    });
    if (!missing || ignored.includes(missing)) return null;
    return (
        <div className="shrink-0 px-4 pt-3 md:px-8">
            <Alert
                tone="warning"
                title={t("layout:address.changed")}
                action={
                    <div className="flex flex-wrap gap-2">
                        <Button size="sm" loading={change.isPending} onClick={() => change.mutate()}>
                            {t("layout:address.use", { address: missing })}
                        </Button>
                        <Button size="sm" variant="outline" onClick={() => setIgnored([...ignored, missing])}>
                            {t("layout:address.ignore")}
                        </Button>
                    </div>
                }
            >
                {t("layout:address.why", { address: missing, known: known?.[0] ?? "—" })}
            </Alert>
        </div>
    );
}
