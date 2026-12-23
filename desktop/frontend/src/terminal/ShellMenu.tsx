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
    shellError,
} from "@/lib/terminalShells";
import { systemOf } from "@/lib/hostSystem";
import FormDialog from "@/components/FormDialog";
import Field from "@/components/Field";
import { useT } from "@/i18n";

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
    const t = useT();
    const choices = systemOf(os).shells;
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
                {t("terminal:shell.custom")}
            </DropdownMenuItem>
        </>
    );
}

interface CustomShellDialogProps {
    os?: string;
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onSubmit: (shell: string) => void;
}

// CustomShellDialog asks for any shell path. The server only rejects
// malformed values; the agent decides whether the path exists and is
// allowed, and a shell it cannot start closes the terminal with why.
export function CustomShellDialog({ os, open, onOpenChange, onSubmit }: CustomShellDialogProps) {
    const t = useT();
    const [draft, setDraft] = useState("");
    const example = systemOf(os).exampleShell;
    const error = draft ? shellError(draft) : null;
    return (
        <FormDialog
            open={open}
            onOpenChange={onOpenChange}
            title={t("terminal:shell.title")}
            description={t("terminal:shell.description", { example })}
            submitLabel={t("terminal:shell.open")}
            submitDisabled={shellError(draft) !== null}
            onSubmit={() => {
                onSubmit(draft);
                onOpenChange(false);
            }}
        >
            <Field label={t("terminal:shell.path")} error={error}>
                <Input
                    placeholder={example}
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
    const t = useT();
    const [customOpen, setCustomOpen] = useState(false);
    return (
        <>
            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <Button
                        size="icon-sm"
                        disabled={disabled}
                        aria-label={t("terminal:shell.openWithOne")}
                        title={t("terminal:shell.choose")}
                        className="ml-px rounded-l-none"
                    >
                        <ChevronDown className="size-3.5" />
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="min-w-[220px]">
                    <DropdownMenuLabel>{t("terminal:shell.openWith")}</DropdownMenuLabel>
                    <DropdownMenuSeparator />
                    <ShellMenuItems
                        os={os}
                        current={rememberedShell(hostId)}
                        onPick={onOpen}
                        onCustom={() => setCustomOpen(true)}
                    />
                </DropdownMenuContent>
            </DropdownMenu>
            <CustomShellDialog os={os} open={customOpen} onOpenChange={setCustomOpen} onSubmit={onOpen} />
        </>
    );
}
