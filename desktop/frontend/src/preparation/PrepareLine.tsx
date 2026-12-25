import { cn } from "@/lib/cn";

/** PrepareLine is the thin line of a progress; percent is how far it is filled. */
export default function PrepareLine({ percent, label, value, className }: { percent: number; label: string; value: string; className?: string }) {
    return (
        <span
            role="progressbar"
            aria-label={label}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(percent)}
            aria-valuetext={value}
            className={cn("block h-0.5 overflow-hidden rounded-full bg-border", className)}
        >
            <span className="block h-full rounded-full bg-text-primary transition-[width] duration-700 ease-out" style={{ width: `${percent}%` }} />
        </span>
    );
}
