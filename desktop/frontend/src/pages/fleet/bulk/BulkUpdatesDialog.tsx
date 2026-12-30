import { useState } from "react";

import { ChoiceGroup } from "@/components/ChoiceCard";
import { checkPackageUpdates } from "@/lib/api";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { useT } from "@/i18n";

// BulkUpdatesDialog begins with a check, whose page offers the install
// (#616).
export default function BulkUpdatesDialog(props: BulkDialogProps) {
    const t = useT();
    const [which, setWhich] = useState("security");
    return (
        <BulkStartDialog
            {...props}
            title={(count) => t("hosts:bulk.updates.title", { count })}
            submit={(count) => t("hosts:bulk.updates.submit", { count })}
            description={t("hosts:bulk.updates.description")}
            lookOnly={t("common:lookOnly.updates")}
            start={(agentIDs) =>
                checkPackageUpdates(props.projectID, {
                    agent_ids: agentIDs,
                    security_only: which === "security",
                    selector: props.selector || undefined,
                })
            }
            data-testid="bulk-updates-dialog"
        >
            <ChoiceGroup
                label={t("hosts:bulk.updates.which")}
                value={which}
                onChange={setWhich}
                className="sm:grid-cols-2"
                choices={[
                    { value: "security", title: t("hosts:bulk.updates.security"), children: t("hosts:bulk.updates.securityHint") },
                    { value: "all", title: t("hosts:bulk.updates.all"), children: t("hosts:bulk.updates.allHint") },
                ]}
            />
        </BulkStartDialog>
    );
}
