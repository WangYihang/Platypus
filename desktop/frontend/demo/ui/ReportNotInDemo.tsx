import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useLanguage } from "@/i18n";

import { texts } from "../texts";

/** In place of the dialog that makes a report on a host. */
export default function ReportNotInDemo({ onClose }: { onClose: () => void }) {
    const text = texts(useLanguage());
    return (
        <Dialog open onOpenChange={onClose}>
            <DialogContent>
                <DialogHeader>
                    <DialogTitle>{text.notInDemo}</DialogTitle>
                    <DialogDescription>{text.notInDemoMore}</DialogDescription>
                </DialogHeader>
            </DialogContent>
        </Dialog>
    );
}
