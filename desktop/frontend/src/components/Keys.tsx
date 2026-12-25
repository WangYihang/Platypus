import { cn } from "@/lib/cn";

/** The label of a key, or of keys to press together. */
export default function Keys({ children, className }: { children: string; className?: string }) {
    return <kbd className={cn("rounded-sm border border-border px-1.5 font-sans text-xs whitespace-nowrap", className)}>{children}</kbd>;
}
