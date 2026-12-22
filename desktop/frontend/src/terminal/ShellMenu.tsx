import { useState } from "react";
import { ChevronDown } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuRadioGroup,
    DropdownMenuRadioItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import {
    DEFAULT_SHELL,
    defaultShellLabel,
    rememberedShell,
    shellChoices,
    shellError,
} from "@/lib/terminalShells";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";

// The shell picker (#500): "Default (bash → sh)", the usual shells for
// the host's OS, the host's remembered custom shell, and "Custom…".
// Picking one opens a new terminal with it.

interface ShellMenuItemsProps {
    os?: string;
    // current is the host's remembered shell, shown as selected.
    current: string;
    onPick: (shell: string) => void;
    onCustom: () => void;
}

export function ShellMenuItems({ os, current, onPick, onCustom }: ShellMenuItemsProps) {
    const choices = shellChoices(os);
    const shells = current && !choices.includes(current) ? [...choices, current] : choices;
    return (
        <>
            <DropdownMenuRadioGroup value={current}>
                <DropdownMenuRadioItem value={DEFAULT_SHELL} onSelect={() => onPick(DEFAULT_SHELL)}>
                    {defaultShellLabel(os)}
                </DropdownMenuRadioItem>
                {shells.map((sh) => (
                    <DropdownMenuRadioItem
                        key={sh}
                        value={sh}
                        onSelect={() => onPick(sh)}
                        className="font-mono text-xs"
                    >
                        {sh}
                    </DropdownMenuRadioItem>
                ))}
            </DropdownMenuRadioGroup>
            <DropdownMenuItem onSelect={onCustom} className="pl-8">
                Custom shell…
            </DropdownMenuItem>
        </>
    );
}

interface CustomShellDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onSubmit: (shell: string) => void;
}

// CustomShellDialog asks for any shell path. The server only rejects
// malformed values; the agent decides whether the path exists and is
// allowed, and a shell it cannot start closes the terminal with why.
export function CustomShellDialog({ open, onOpenChange, onSubmit }: CustomShellDialogProps) {
    const [draft, setDraft] = useState("");
    const error = draft ? shellError(draft) : null;
    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title="Open a custom shell"
            description="The command the terminal runs, e.g. /usr/bin/fish. There is no fallback: if the host lacks it, the terminal closes and says why."
            submitLabel="Open"
            submitDisabled={shellError(draft) !== null}
            onSubmit={() => {
                onSubmit(draft);
                onOpenChange(false);
            }}
        >
            <Field label="Shell path" error={error}>
                <Input
                    placeholder="/usr/bin/fish"
                    value={draft}
                    onChange={(e) => setDraft(e.target.value)}
                    className="font-mono"
                    autoFocus
                />
            </Field>
        </FormDialog>
    );
}

interface ShellPickerButtonProps {
    os?: string;
    hostId: string;
    disabled?: boolean;
    onOpen: (shell: string) => void;
}

// ShellPickerButton is the chevron joined to the right of an "Open
// terminal" button: a menu of shells, each opening a new terminal
// with it.
export function ShellPickerButton({ os, hostId, disabled, onOpen }: ShellPickerButtonProps) {
    const [customOpen, setCustomOpen] = useState(false);
    return (
        <>
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <Button
                        size="icon-sm"
                        variant="outline"
                        disabled={disabled}
                        aria-label="Open terminal with a shell"
                        title="Choose the shell to open"
                        className="w-5 rounded-l-none border-l-0"
                    >
                        <ChevronDown className="size-3" />
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="min-w-[220px]">
                    <DropdownMenuLabel>Open terminal with</DropdownMenuLabel>
                    <DropdownMenuSeparator />
                    <ShellMenuItems
                        os={os}
                        current={rememberedShell(hostId)}
                        onPick={onOpen}
                        onCustom={() => setCustomOpen(true)}
                    />
                </DropdownMenuContent>
            </DropdownMenu>
            <CustomShellDialog open={customOpen} onOpenChange={setCustomOpen} onSubmit={onOpen} />
        </>
    );
}
