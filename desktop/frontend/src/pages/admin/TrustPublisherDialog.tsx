import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { publisherKeyID, trustPluginPublisher } from "@/lib/api/plugin_publishers";
import { humanizeError } from "@/lib/humanizeError";
import { useResetOnOpen } from "@/lib/useOnValueChange";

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

    const trust = useMutation({
        mutationFn: () => trustPluginPublisher(derived ?? "", pubkey, name.trim()),
        onSuccess: (p) => {
            toast.success(`Trusting ${p.name || p.key_id}`);
            onTrusted();
            onClose();
        },
        onError: (e) => toast.error(`Trust: ${humanizeError(e)}`),
    });

    return (
        <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
            <DialogContent className="sm:max-w-xl" data-testid="trust-publisher-dialog">
                <DialogHeader>
                    <DialogTitle>Trust a publisher key{initial?.keyID ? ` ${initial.keyID}` : ""}</DialogTitle>
                    <DialogDescription>
                        Plugins signed by a trusted key install even when unknown publishers are not allowed. Check
                        the key id with the publisher before you trust it.
                    </DialogDescription>
                </DialogHeader>
                <div className="flex flex-col gap-3">
                    <div className="flex flex-col gap-1.5">
                        <Label htmlFor="trust-pubkey">Public key (.pub file)</Label>
                        <Textarea
                            id="trust-pubkey"
                            className="font-mono text-xs"
                            rows={3}
                            placeholder={"untrusted comment: minisign public key …\nRWT…"}
                            value={pubkey}
                            onChange={(e) => setPubkey(e.target.value)}
                        />
                        <div className="text-xs text-text-secondary">
                            {problem ? (
                                <span role="alert" className="text-danger">
                                    {problem}
                                </span>
                            ) : derived ? (
                                <>
                                    Key id <span className="font-mono">{derived}</span>
                                </>
                            ) : null}
                        </div>
                    </div>
                    <div className="flex flex-col gap-1.5">
                        <Label htmlFor="trust-name">Name</Label>
                        <Input
                            id="trust-name"
                            placeholder="Acme Corp"
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                        />
                    </div>
                </div>
                <DialogFooter>
                    <Button variant="outline" onClick={onClose}>
                        Cancel
                    </Button>
                    <Button
                        data-testid="trust-publisher-save"
                        disabled={!derived || !!problem || trust.isPending}
                        onClick={() => trust.mutate()}
                    >
                        Trust key
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
