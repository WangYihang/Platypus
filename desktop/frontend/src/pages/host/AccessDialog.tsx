import AccessChanges from "@/components/AccessChanges";
import ConfirmDialog from "@/components/ConfirmDialog";
import type { AccessChange } from "@/lib/hostLimit";
import { useT } from "@/i18n";

interface Props {
    projectID: string;
    tag: string;
    changes: readonly AccessChange[];
    onConfirm: () => Promise<unknown>;
    onClose: () => void;
}

// AccessDialog asks before a tag changes who sees a host.
export default function AccessDialog({ projectID, tag, changes, onConfirm, onClose }: Props) {
    const t = useT();
    return (
        <ConfirmDialog open onOpenChange={(open) => !open && onClose()} title={t("common:tagAccess.title")} confirmLabel={t("common:tagAccess.confirm")} onConfirm={onConfirm}>
            <AccessChanges one projectID={projectID} tag={tag} changes={changes} />
        </ConfirmDialog>
    );
}
