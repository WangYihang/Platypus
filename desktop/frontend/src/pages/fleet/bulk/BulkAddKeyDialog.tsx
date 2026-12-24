import { useState } from "react";

import Field from "@/components/Field";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { addSSHKeys } from "@/lib/api";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { useT } from "@/i18n";

// BulkAddKeyDialog lets the holders of keys sign in as one user (#650).
export default function BulkAddKeyDialog(props: BulkDialogProps) {
    const t = useT();
    const [text, setText] = useState("");
    const [user, setUser] = useState("");
    const keys = text.split("\n").map((line) => line.trim()).filter(Boolean);
    return (
        <BulkStartDialog
            {...props}
            title={(count) => t("hosts:bulk.addKey.title", { count })}
            submit={(count) => t("hosts:bulk.addKey.submit", { count })}
            description={t("hosts:bulk.addKey.description")}
            disabled={keys.length === 0 || !user.trim()}
            confirm="count"
            destructive={false}
            start={(agentIDs) =>
                addSSHKeys(props.projectID, {
                    agent_ids: agentIDs,
                    user: user.trim(),
                    keys,
                    selector: props.selector || undefined,
                })
            }
            data-testid="bulk-add-key-dialog"
        >
            <Field label={t("hosts:bulk.addKey.keys")} hint={t("hosts:bulk.addKey.keysHint")}>
                <Textarea
                    className="field-sizing-fixed font-mono text-xs break-all"
                    rows={3}
                    spellCheck={false}
                    value={text}
                    onChange={(e) => setText(e.target.value)}
                />
            </Field>
            <Field label={t("hosts:bulk.addKey.user")} hint={t("hosts:bulk.addKey.userHint")}>
                <Input className="max-w-60 font-mono" autoComplete="off" spellCheck={false} value={user} onChange={(e) => setUser(e.target.value)} />
            </Field>
        </BulkStartDialog>
    );
}
