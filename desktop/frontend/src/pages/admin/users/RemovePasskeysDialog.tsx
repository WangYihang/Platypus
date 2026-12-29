import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";

import ConfirmDialog from "@/components/ConfirmDialog";
import { Alert } from "@/components/ui/alert";
import type { UserRow } from "@/lib/api";
import { removePasskeysOf } from "@/lib/api/passkeys";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

// RemovePasskeysDialog helps somebody who lost a device. Mount it to open it.
export default function RemovePasskeysDialog({ user: { id, username: user, passkeys: count }, onClose }: { user: UserRow; onClose: () => void }) {
    const t = useT();
    const queryClient = useQueryClient();

    async function confirm() {
        await removePasskeysOf(id);
        toast.success(t("admin:users.passkeys.removed", { user }));
        void queryClient.invalidateQueries({ queryKey: qk.adminUsers() });
    }

    return (
        <ConfirmDialog
            open
            onOpenChange={(o) => !o && onClose()}
            title={t("admin:users.passkeys.title", { user })}
            description={t("admin:users.passkeys.description", { user, count })}
            confirmLabel={t("common:actions.remove")}
            destructive
            onConfirm={confirm}
        >
            <Alert tone="warning">{t("admin:users.secondFactor.whoAsks", { user })}</Alert>
        </ConfirmDialog>
    );
}
