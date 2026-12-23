import { type ReactNode, useState } from "react";

import InlineError from "@/components/InlineError";
import {
    AlertDialog,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: ReactNode;
    description?: ReactNode;
    // The verb: "Remove", "Revoke". Never "OK".
    confirmLabel: string;
    // For anything that deletes, revokes, stops or cannot be undone.
    destructive?: boolean;
    confirmDisabled?: boolean;
    // The dialog stays open, busy, until this settles; if it throws, the
    // error shows in the dialog.
    onConfirm: () => unknown;
    // What the user needs to see or fill in before deciding.
    children?: ReactNode;
}

// ConfirmDialog asks before an action. It is the only user of
// ui/alert-dialog, so every confirmation looks and behaves the same.
export default function ConfirmDialog({
    open,
    onOpenChange,
    title,
    description,
    confirmLabel,
    destructive = false,
    confirmDisabled = false,
    onConfirm,
    children,
}: Props) {
    const t = useT();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);

    function change(next: boolean) {
        if (busy) return;
        setError(null);
        onOpenChange(next);
    }

    async function confirm() {
        setBusy(true);
        setError(null);
        try {
            await onConfirm();
            onOpenChange(false);
        } catch (e) {
            setError(e);
        } finally {
            setBusy(false);
        }
    }

    return (
        <AlertDialog open={open} onOpenChange={change}>
            <AlertDialogContent {...(description ? {} : { "aria-describedby": undefined })}>
                <AlertDialogHeader>
                    <AlertDialogTitle>{title}</AlertDialogTitle>
                    {description && (
                        <AlertDialogDescription asChild>
                            <div>{description}</div>
                        </AlertDialogDescription>
                    )}
                </AlertDialogHeader>
                {children}
                <InlineError error={error} />
                <AlertDialogFooter>
                    <AlertDialogCancel disabled={busy}>{t("common:actions.cancel")}</AlertDialogCancel>
                    <Button
                        type="button"
                        variant={destructive ? "destructive" : "default"}
                        disabled={confirmDisabled}
                        loading={busy}
                        onClick={() => void confirm()}
                    >
                        {confirmLabel}
                    </Button>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}
