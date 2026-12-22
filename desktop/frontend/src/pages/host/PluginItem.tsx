import type { ReactNode } from "react";

import Card from "@/components/Card";
import Mono from "@/components/Mono";
import { Badge } from "@/components/ui/badge";
import { capabilityMeta } from "@/lib/capabilities";

// PluginItem is one plugin in a list: its name, version, id, description
// and capabilities, with the controls on the right.
export default function PluginItem({
    id,
    name,
    version,
    badges,
    description,
    capabilities = [],
    actions,
    children,
}: {
    id: string;
    name: string;
    version?: string;
    badges?: ReactNode;
    description?: string;
    capabilities?: string[];
    actions?: ReactNode;
    children?: ReactNode;
}) {
    return (
        <li>
            <Card>
                <div className="flex flex-wrap items-center gap-3">
                    <div className="grid min-w-60 flex-1 gap-1">
                        <div className="flex flex-wrap items-center gap-2">
                            <span className="font-semibold">{name}</span>
                            {version && <span className="font-mono text-xs text-text-muted">v{version}</span>}
                            {badges}
                        </div>
                        {name !== id && <span className="text-xs text-text-muted"><Mono>{id}</Mono></span>}
                        {description && <p title={description} className="line-clamp-3 text-xs text-text-secondary">{description}</p>}
                        {children}
                        {capabilities.length > 0 && (
                            <div className="flex flex-wrap gap-1">
                                {capabilities.map((c) => (
                                    <Badge key={c} className="font-mono" title={capabilityMeta(c).summary}>
                                        {c}
                                    </Badge>
                                ))}
                            </div>
                        )}
                    </div>
                    {actions && <div className="flex items-center gap-2">{actions}</div>}
                </div>
            </Card>
        </li>
    );
}
