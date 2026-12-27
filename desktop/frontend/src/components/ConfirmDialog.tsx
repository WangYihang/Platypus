import type { ReactNode } from "react";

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

import { type StillHere, useAction } from "./useAction";

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: ReactNode;
    // What it is done to, for the messages, if the title does not say.
    about?: string;
    description?: ReactNode;
    // The verb: "Remove", "Revoke". Never "OK".
    confirmLabel: string;
    // For anything that deletes, revokes, stops or cannot be undone.
    destructive?: boolean;
    // What it means to leave the dialog, if not "Cancel".
    leaveLabel?: string;
    confirmDisabled?: boolean;
    // The dialog stays open, busy, until this settles; if it throws, the
    // error shows in the dialog.
    onConfirm: (here: StillHere) => unknown;
    // It cannot be left while it is busy, as its answer is shown only once.
    stays?: boolean;
    // When it is left while busy: closes what is open behind it.
    onLeave?: () => void;
    // What the user needs to see or fill in before deciding.
    children?: ReactNode;
}

// ConfirmDialog asks before an action. It is the only user of
// ui/alert-dialog, so every confirmation looks and behaves the same.
export default function ConfirmDialog({
    open,
    onOpenChange,
    title,
    about,
    description,
    confirmLabel,
    destructive = false,
    leaveLabel,
    confirmDisabled = false,
    onConfirm,
    stays,
    onLeave,
    children,
}: Props) {
    const t = useT();
    const close = () => onOpenChange(false);
    const { busy, error, run, leave, mayLeave, goesOn } = useAction({ what: typeof title === "string" ? title : confirmLabel, about, close, onLeave, stays });

    return (
        <AlertDialog open={open} onOpenChange={(next) => !next && leave()}>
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
                    <AlertDialogCancel disabled={!mayLeave}>{goesOn ? t("common:background.goOn") : (leaveLabel ?? t("common:actions.cancel"))}</AlertDialogCancel>
                    <Button
                        type="button"
                        variant={destructive ? "destructive" : "default"}
                        disabled={confirmDisabled}
                        loading={busy}
                        onClick={() => void run(onConfirm, close)}
                    >
                        {confirmLabel}
                    </Button>
                </AlertDialogFooter>
            </AlertDialogContent>
        </AlertDialog>
    );
}
