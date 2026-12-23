import { ChevronsUpDown } from "lucide-react";
import { type ComponentProps, type ReactNode, Suspense, useState } from "react";

import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { cn } from "@/lib/cn";

import type { Command } from "./commandRank";
import { lazyPart } from "@/components/lazyPart";
import { useT } from "@/i18n";

// cmdk is only needed once a list opens.
const CommandMenu = lazyPart(() => import("./CommandMenu"));

// CrumbButton is one step of the location in the top bar. It opens a menu
// to switch it; other props go to the button.
export function CrumbButton({ children, className, ...props }: ComponentProps<typeof Button>) {
    return (
        <Button
            variant="ghost"
            size="sm"
            className={cn("min-w-0 shrink gap-1 px-1 text-base has-[>svg]:px-1 md:gap-2 md:px-2 md:has-[>svg]:px-2", className)}
            {...props}
        >
            {children}
            <ChevronsUpDown aria-hidden className="size-3.5 text-text-muted" />
        </Button>
    );
}

export function CrumbSlash({ className }: { className?: string }) {
    return (
        <span aria-hidden className={cn("shrink-0 text-lg text-border-strong", className)}>
            /
        </span>
    );
}

interface Props extends Omit<ComponentProps<typeof Button>, "children"> {
    // What is switched.
    what: "project" | "host";
    current: string;
    commands: readonly Command[];
    footer?: (close: () => void) => ReactNode;
    /** There are more than commands; onQuery hears what to look for. */
    more?: boolean;
    onQuery?: (query: string) => void;
    onOpenChange?: (open: boolean) => void;
}

// SwitchCrumb is a step whose alternatives are a searchable list.
export function SwitchCrumb({ what, current, commands, footer, more, onQuery, onOpenChange, ...button }: Props) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const close = () => setOpen(false);
    return (
        <Popover
            open={open}
            onOpenChange={(o) => {
                setOpen(o);
                onOpenChange?.(o);
            }}
        >
            <PopoverTrigger asChild>
                <CrumbButton aria-label={t(`layout:switch.current.${what}`, { current })} {...button}>
                    <span className="truncate">{current}</span>
                </CrumbButton>
            </PopoverTrigger>
            <PopoverContent align="start" aria-label={t(`layout:switch.do.${what}`)} className="w-72 p-0">
                <Suspense fallback={null}>
                    <CommandMenu
                        label={t(`layout:switch.do.${what}`)}
                        placeholder={t(`layout:switch.find.${what}`)}
                        commands={commands}
                        more={more}
                        onQuery={onQuery}
                        onRun={(c) => {
                            close();
                            c.run();
                        }}
                        footer={footer?.(close)}
                    />
                </Suspense>
            </PopoverContent>
        </Popover>
    );
}
