import { type FormEvent, type ReactNode, useState } from "react";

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

interface Props {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: ReactNode;
    description?: ReactNode;
    submitLabel?: string;
    submitDisabled?: boolean;
    // The dialog is busy until this settles; if it throws, the error shows
    // in the dialog. Closing on success is up to the caller. With
    // react-hook-form pass form.handleSubmit(save).
    onSubmit: () => unknown;
    // More buttons beside submit, such as "Add another" or "Back".
    extraActions?: ReactNode;
    children: ReactNode;
}

// FormDialog is a dialog that collects input: the heading, the fields and
// Cancel / submit. To ask "are you sure" use ConfirmDialog.
export default function FormDialog({
    open,
    onOpenChange,
    title,
    description,
    submitLabel = "Save",
    submitDisabled = false,
    onSubmit,
    extraActions,
    children,
}: Props) {
    const [submitting, setSubmitting] = useState(false);
    const [error, setError] = useState<unknown>(null);

    function change(next: boolean) {
        if (submitting) return;
        setError(null);
        onOpenChange(next);
    }

    async function submit(e: FormEvent) {
        e.preventDefault();
        // A dialog inside another form must not submit that one too.
        e.stopPropagation();
        if (submitting || submitDisabled) return;
        setSubmitting(true);
        setError(null);
        try {
            await onSubmit();
        } catch (err) {
            setError(err);
        } finally {
            setSubmitting(false);
        }
    }

    return (
        <Dialog open={open} onOpenChange={change}>
            <DialogContent
                className="max-h-[calc(100vh-2rem)] overflow-y-auto"
                {...(description ? {} : { "aria-describedby": undefined })}
            >
                <form onSubmit={(e) => void submit(e)} className="grid min-w-0 gap-4">
                    <DialogHeader>
                        <DialogTitle>{title}</DialogTitle>
                        {description && <DialogDescription>{description}</DialogDescription>}
                    </DialogHeader>
                    {children}
                    <InlineError error={error} />
                    <DialogFooter>
                        <Button type="button" variant="outline" onClick={() => change(false)}>
                            Cancel
                        </Button>
                        {extraActions}
                        <Button type="submit" loading={submitting} disabled={submitDisabled}>
                            {submitLabel}
                        </Button>
                    </DialogFooter>
                </form>
            </DialogContent>
        </Dialog>
    );
}
