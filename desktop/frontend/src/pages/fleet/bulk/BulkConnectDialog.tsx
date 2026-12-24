import { useState } from "react";

import { useT } from "@/i18n";
import { startConnectionCheck } from "@/lib/api";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import ConnectionFields, { NO_CONNECTION, connectionOf } from "./ConnectionFields";

// BulkConnectDialog asks many hosts whether they reach one address (#606).
export default function BulkConnectDialog(props: BulkDialogProps) {
    const t = useT();
    const [input, setInput] = useState(NO_CONNECTION);
    const connection = connectionOf(input);
    return (
        <BulkStartDialog
            {...props}
            title={(count) => t("hosts:bulk.connect.title", { count })}
            submit={(count) => t("hosts:bulk.connect.submit", { count })}
            description={t("hosts:bulk.connect.which")}
            disabled={!connection}
            start={(agentIDs) => startConnectionCheck(props.projectID, { agent_ids: agentIDs, ...connection!, selector: props.selector || undefined })}
            data-testid="bulk-connect-dialog"
        >
            <ConnectionFields value={input} onChange={setInput} />
        </BulkStartDialog>
    );
}
