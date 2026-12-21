import { useState } from "react";
import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import type { ScopeApproval, ScopeChange } from "@/lib/api/agents/plugins";

import ScopeChangeView from "./ScopeChangeView";

// ApproveScopeChange shows a scope change and the button that goes
// ahead with it (#475). When the change needs approval the button
// stays disabled until the operator ticks the box, and it sends the
// change's digest, so the server applies exactly the change shown.
// Key it by change.digest so a new change clears the tick.
export default function ApproveScopeChange({
    change,
    needsApproval,
    action,
    busy = false,
    disabled = false,
    onGo,
}: {
    change: ScopeChange;
    needsApproval: boolean;
    /** The button's label, e.g. "Upgrade" or "Approve and install". */
    action: string;
    busy?: boolean;
    disabled?: boolean;
    onGo: (approve?: ScopeApproval) => void;
}) {
    const [approved, setApproved] = useState(false);
    const id = `approve-${change.digest.slice(0, 12)}`;
    return (
        <div data-testid="scope-approval" className="flex flex-col gap-3">
            <ScopeChangeView change={change} />
            {needsApproval && (
                <div className="flex items-start gap-2">
                    <Checkbox
                        id={id}
                        data-testid="scope-approval-check"
                        checked={approved}
                        onCheckedChange={(v) => setApproved(v === true)}
                    />
                    <Label htmlFor={id} className="text-sm leading-snug">
                        I reviewed this change and approve that {change.plugin_id} {change.to_version} may do more than the
                        version installed now.
                    </Label>
                </div>
            )}
            <div className="flex justify-end">
                <Button
                    data-testid="scope-approval-go"
                    disabled={busy || disabled || (needsApproval && !approved)}
                    onClick={() => onGo(needsApproval ? { digest: change.digest } : undefined)}
                >
                    {busy && <Loader2 className="size-3.5 animate-spin" />}
                    {action}
                </Button>
            </div>
        </div>
    );
}
