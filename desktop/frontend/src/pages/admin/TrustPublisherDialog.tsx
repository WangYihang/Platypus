import { useState } from "react";
import { toast } from "sonner";

import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { publisherKeyID, trustPluginPublisher } from "@/lib/api/plugin_publishers";
import { useResetOnOpen } from "@/lib/useOnValueChange";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";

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
    if (!derived) return "This is not a minisign public key.";
    if (want && derived !== want.toLowerCase()) return `This key has id ${derived}, not ${want}.`;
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
    const open = initial !== null;
    const [pubkey, setPubkey] = useState("");
    const [name, setName] = useState("");
    useResetOnOpen(open, () => {
        setPubkey(initial?.pubkey ?? "");
        setName(initial?.name ?? "");
    });
    const derived = publisherKeyID(pubkey);
    const problem = keyProblem(pubkey, derived, initial?.keyID);

    async function trust() {
        const p = await trustPluginPublisher(derived ?? "", pubkey, name.trim());
        toast.success(`Trusting ${p.name || p.key_id}`);
        onTrusted();
        onClose();
    }

    return (
        <FormDialog
            open={open}
            onOpenChange={(o) => !o && onClose()}
            title={`Trust a publisher key${initial?.keyID ? ` ${initial.keyID}` : ""}`}
            description="Plugins signed by a trusted key install even when unknown publishers are not allowed. Check the key id with the publisher before you trust it."
            submitLabel="Trust key"
            submitDisabled={!derived || !!problem}
            onSubmit={trust}
        >
            <Field
                label="Public key (.pub file)"
                error={problem}
                hint={
                    derived && (
                        <>
                            Key id <span className="font-mono">{derived}</span>
                        </>
                    )
                }
            >
                <Textarea
                    className="font-mono text-xs"
                    rows={3}
                    placeholder={"untrusted comment: minisign public key …\nRWT…"}
                    value={pubkey}
                    onChange={(e) => setPubkey(e.target.value)}
                />
            </Field>
            <Field label="Name">
                <Input placeholder="Acme Corp" value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
        </FormDialog>
    );
}
