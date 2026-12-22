import { Badge } from "@/components/ui/badge";
import type { Tone } from "@/layout/theme";

// CountBadge is a number beside a tab or a sidebar entry. `label` says
// what is counted. Nothing shows for zero.
export default function CountBadge({ count, label, tone = "warning" }: { count: number; label: string; tone?: Tone }) {
    if (count <= 0) return null;
    return (
        <Badge tone={tone} aria-label={label} role="img" title={label} className="min-w-5 justify-center rounded-full py-0.5 leading-4">
            {count}
        </Badge>
    );
}
