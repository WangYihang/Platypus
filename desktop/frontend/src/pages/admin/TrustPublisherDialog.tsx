import { useState } from "react";
import { toast } from "sonner";

import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { publisherKeyID, trustPluginPublisher } from "@/lib/api/plugin_publishers";
import { useResetOnOpen } from "@/lib/useOnValueChange";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";
import { t, useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { StillHere } from "@/components/useAction";

/** What the dialog opens with: a listed key (its id, and its public
 *  key when the server has it) or nothing, to paste one. */
export interface TrustInitial {
    keyID?: string;
    pubkey?: string;
    name?: string;
}

/** Why the pasted key cannot be trusted as asked, or null. */
function keyProblem(pubkey: string, derived: string | null, want?: string): string | null {
    if (!pubkey.trim()) return null;
    if (!derived) return t("admin:publishers.trust.notAKey");
    if (want && derived !== want.toLowerCase()) return t("admin:publishers.trust.otherKey", { id: derived, want });
    return null;
}

// TrustPublisherDialog trusts a publisher key (#475): paste the .pub
// file (`platypus-cli plugin keygen` wrote it; get it from the author
// through a channel you trust) and a display name. The key id is read
// from the key, and must match the listed key the dialog opened for.
export default function TrustPublisherDialog({
    initial,
    onClose,
    onTrusted,
}: {
    initial: TrustInitial | null;
    onClose: () => void;
    onTrusted: () => void;
}) {
    const t = useT();
    const open = initial !== null;
    const [pubkey, setPubkey] = useState("");
    const [name, setName] = useState("");
    useResetOnOpen(open, () => {
        setPubkey(initial?.pubkey ?? "");
        setName(initial?.name ?? "");
    });
    const derived = publisherKeyID(pubkey);
    const problem = keyProblem(pubkey, derived, initial?.keyID);

    async function trust(here: StillHere) {
        const p = await trustPluginPublisher(derived ?? "", pubkey, name.trim());
        toast.success(t("admin:publishers.trust.done", { publisher: p.name || p.key_id }));
        onTrusted();
        if (here()) onClose();
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={(o) => !o && onClose()}
            title={initial?.keyID ? t("admin:publishers.trust.titleOf", { id: initial.keyID }) : t("admin:publishers.trust.title")}
            description={t("admin:publishers.trust.description")}
            submitLabel={t("admin:publishers.trust.submit")}
            submitDisabled={!derived || !!problem}
            onSubmit={trust}
        >
            <Field
                label={t("admin:publishers.trust.key")}
                error={problem}
                hint={
                    derived && (
                        <Trans
                            k="admin:publishers.trust.keyID"
                            values={{ id: derived }}
                            parts={{ mono: <span className="font-mono" /> }}
                        />
                    )
                }
            >
                <Textarea
                    className="font-mono text-xs"
                    rows={3}
                    placeholder={"untrusted comment: minisign public key …\nRWT…"} // i18n-ignore: what such a file looks like
                    value={pubkey}
                    onChange={(e) => setPubkey(e.target.value)}
                />
            </Field>
            <Field label={t("common:labels.name")}>
                <Input placeholder={t("admin:publishers.trust.example")} value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
        </FormDialog>
    );
}
