import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
import { Alert } from "@/components/ui/alert";
import { type UserRow, removeSecondFactorOf } from "@/lib/api";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

// RemoveFactorDialog helps somebody who lost their phone. Mount it to open it.
export default function RemoveFactorDialog({ user: { id, username: user }, onClose }: { user: UserRow; onClose: () => void }) {
    const t = useT();
    const queryClient = useQueryClient();

    async function confirm() {
        await removeSecondFactorOf(id);
        toast.success(t("admin:users.secondFactor.removed", { user }));
        void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
    }

    return (
        <ConfirmDialog
            open
            onOpenChange={(o) => !o && onClose()}
            title={t("admin:users.secondFactor.title", { user })}
            description={t("admin:users.secondFactor.description", { user })}
            confirmLabel={t("common:actions.remove")}
            destructive
            onConfirm={confirm}
        >
            <Alert tone="warning">{t("admin:users.secondFactor.whoAsks", { user })}</Alert>
        </ConfirmDialog>
    );
}
