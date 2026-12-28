import type { FormEvent, ReactNode } from "react";

import InlineError from "@/components/InlineError";
import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

import { type StillHere, useAction } from "./useAction";

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: ReactNode;
    // What it is done to, for the messages, if the title does not say.
    about?: string;
    description?: ReactNode;
    submitLabel?: string;
    // "Close" where what was done stays done.
    cancelLabel?: string;
    submitDisabled?: boolean;
    // For what cannot be undone, such as running a command.
    destructive?: boolean;
    // Room for a list or two columns.
    wide?: boolean;
    // The dialog is busy until this settles; if it throws, the error shows
    // in the dialog. Closing on success is up to the caller, if the user is
    // still here. With react-hook-form pass form.handleSubmit(save). Without
    // it the dialog only shows something, and Close is its only button.
    onSubmit?: (here: StillHere) => unknown;
    // It cannot be left while it is busy, as its answer is shown only once.
    stays?: boolean;
    // More buttons beside submit, such as "Add another" or "Back".
    extraActions?: ReactNode;
    children: ReactNode;
    "data-testid"?: string;
}

// FormDialog is a dialog that collects input: the heading, the fields and
// Cancel / submit. To ask "are you sure" use ConfirmDialog.
export default function FormDialog({
    open,
    onOpenChange,
    title,
    about,
    description,
    submitLabel,
    cancelLabel,
    submitDisabled = false,
    destructive = false,
    wide = false,
    onSubmit,
    stays,
    extraActions,
    children,
    "data-testid": testID,
}: Props) {
    const t = useT();
    const { busy, error, run, leave, mayLeave, goesOn } = useAction({
        what: typeof title === "string" ? title : (submitLabel ?? ""),
        about,
        close: () => onOpenChange(false),
        stays,
    });

    function submit(e: FormEvent) {
        e.preventDefault();
        // A dialog inside another form must not submit that one too.
        e.stopPropagation();
        if (!onSubmit || busy || submitDisabled) return;
        void run(onSubmit);
    }

    return (
        <Dialog open={open} onOpenChange={(next) => !next && leave()} saved={!onSubmit}>
            <DialogContent
                className={cn("max-h-[calc(100vh-2rem)] overflow-y-auto", wide && "sm:max-w-3xl")}
                data-testid={testID}
                {...(description ? {} : { "aria-describedby": undefined })}
            >
                <form onSubmit={submit} className="grid min-w-0 gap-4">
                    <DialogHeader>
                        <DialogTitle>{title}</DialogTitle>
                        {description && <DialogDescription>{description}</DialogDescription>}
                    </DialogHeader>
                    {children}
                    <InlineError error={error} />
                    <DialogFooter>
                        <Button type="button" variant="outline" disabled={!mayLeave} onClick={leave}>
                            {goesOn ? t("common:background.goOn") : cancelLabel ?? t(onSubmit ? "common:actions.cancel" : "common:actions.close")}
                        </Button>
                        {extraActions}
                        {onSubmit && (
                            <Button type="submit" variant={destructive ? "destructive" : "default"} loading={busy} disabled={submitDisabled}>
                                {submitLabel ?? t("common:actions.save")}
                            </Button>
                        )}
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    );
}
