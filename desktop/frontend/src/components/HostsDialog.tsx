import { useState } from "react";

import AccessEnds from "@/components/AccessEnds";
import FormDialog from "@/components/FormDialog";
import HostsField from "@/components/HostsField";
import { useT } from "@/i18n";

interface Props {
    userID: string;
    user: string;
    project: { id: string; name: string };
    /** The tags of the hosts they see now; undefined for every host. */
    hosts: string[] | undefined;
    /** null: every host. */
    onSave: (hosts: string[] | null) => Promise<void>;
    onClose: () => void;
}

// HostsDialog changes which hosts a member sees. Mount it to open it.
export default function HostsDialog({ userID, user, project, hosts, onSave, onClose }: Props) {
    const t = useT();
    const [value, setValue] = useState(hosts);
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t("common:hostLimit.title", { user, project: project.name })}
            submitDisabled={value?.length === 0}
            onSubmit={async (here) => {
                await onSave(value ?? null);
                if (here()) onClose();
            }}
        >
            <HostsField projectID={project.id} value={value} onChange={setValue} />
            <p className="text-sm text-text-muted">{t("common:hostLimit.lastAdmin")}</p>
            {!hosts && value && <AccessEnds projectID={project.id} person={{ id: userID, username: user }} />}
        </FormDialog>
    );
}
