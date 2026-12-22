import type { ReactNode } from "react";

import { cn } from "@/lib/cn";

interface Props {
    children?: ReactNode;
    header?: ReactNode;
    // Right-hand side of the header row.
    actions?: ReactNode;
    footer?: ReactNode;
    // For content that brings its own padding, such as a table.
    flush?: boolean;
    className?: string;
    onClick?: () => void;
    "data-testid"?: string;
}

// Card is a box: a 1px border on the page background, no fill and no
// shadow. With onClick the whole card is a button.
export default function Card({
    children,
    header,
    actions,
    footer,
    flush = false,
    className,
    onClick,
    "data-testid": dataTestid,
}: Props) {
    return (
        <div
            className={cn(
                // With overflow hidden a flex column may shrink the card
                // below its content and clip it (#525).
                "shrink-0 overflow-hidden rounded-lg border border-border",
                onClick &&
                    "cursor-pointer transition-colors outline-none hover:border-border-strong focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50",
                className,
            )}
            data-slot="card"
            data-testid={dataTestid}
            onClick={onClick}
            role={onClick && "button"}
            tabIndex={onClick && 0}
            onKeyDown={
                onClick &&
                ((e) => {
                    if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
                    e.preventDefault();
                    onClick();
                })
            }
        >
            {header && (
                <div className="flex min-h-12 flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-2">
                    <div className="min-w-0 text-base font-semibold text-text-primary">{header}</div>
                    {actions}
                </div>
            )}
            {children !== undefined && children !== null && (
                <div className={flush ? undefined : "p-4"}>{children}</div>
            )}
            {footer && (
                <div className="border-t border-border px-4 py-3 text-xs text-text-secondary">{footer}</div>
            )}
        </div>
    );
}
