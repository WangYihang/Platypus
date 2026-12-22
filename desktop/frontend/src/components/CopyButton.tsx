import { Copy } from "lucide-react";

import { Button } from "@/components/ui/button";
import { copyText } from "@/lib/clipboard";

interface Props {
    text: string;
    // The visible label, or the accessible name with `iconOnly`.
    label?: string;
    iconOnly?: boolean;
    successMessage?: string;
}

// CopyButton copies a value the user will paste elsewhere: a command, a
// secret, a URL, an ID. In a menu use copyText from lib/clipboard.
export default function CopyButton({ text, label = "Copy", iconOnly = false, successMessage }: Props) {
    return (
        <Button
            type="button"
            size={iconOnly ? "icon-xs" : "sm"}
            variant={iconOnly ? "ghost" : "outline"}
            aria-label={iconOnly ? label : undefined}
            title={iconOnly ? label : undefined}
            onClick={() => void copyText(text, successMessage)}
        >
            <Copy />
            {!iconOnly && label}
        </Button>
    );
}
