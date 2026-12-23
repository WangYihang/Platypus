import type { ReactNode } from "react";

import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { useT } from "@/i18n";

interface Props {
    open: boolean;
    title: ReactNode;
    description?: ReactNode;
    onSaved: () => void;
    // A CopyBlock with the secret, and what goes with it.
    children: ReactNode;
}

// SecretDialog shows a secret the server will not show again. Escape, a
// click outside and a close button do nothing or do not exist: it closes
// only when the user says the secret is saved.
export default function SecretDialog({ open, title, description, onSaved, children }: Props) {
    const t = useT();
    return (
        <Dialog open={open}>
            <DialogContent
                showCloseButton={false}
                onEscapeKeyDown={(e) => e.preventDefault()}
                onInteractOutside={(e) => e.preventDefault()}
                className="sm:max-w-xl"
                {...(description ? {} : { "aria-describedby": undefined })}
            >
                <DialogHeader>
                    <DialogTitle>{title}</DialogTitle>
                    {description && <DialogDescription>{description}</DialogDescription>}
                </DialogHeader>
                <div className="grid min-w-0 gap-4">
                    <Alert tone="warning">{t("common:secret.once")}</Alert>
                    {children}
                </div>
                <DialogFooter>
                    <Button type="button" onClick={onSaved}>
                        {t("common:secret.saved")}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
