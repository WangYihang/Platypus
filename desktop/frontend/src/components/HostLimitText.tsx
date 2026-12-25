import { Badge } from "@/components/ui/badge";
import { type HostLimit, limitText } from "@/lib/hostLimit";
import { useT } from "@/i18n";

// HostLimitText is which hosts a member sees, in a table.
export default function HostLimitText({ hosts }: { hosts: HostLimit }) {
    const t = useT();
    if (!hosts.host_tags?.length) return limitText(t, hosts);
    return (
        <ul className="flex flex-wrap gap-1" aria-label={limitText(t, hosts)}>
            {hosts.host_tags.map((tag) => (
                <li key={tag} className="max-w-full">
                    <Badge className="max-w-60 font-mono font-normal">
                        <span className="truncate">{tag}</span>
                    </Badge>
                </li>
            ))}
        </ul>
    );
}
