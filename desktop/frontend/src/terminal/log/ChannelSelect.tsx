import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectSeparator, SelectTrigger, SelectValue } from "@/components/ui/select";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

import type { HostLog, PluginChannel } from "./channels";

export const TRIGGER = "min-w-0 gap-1 border-transparent px-2 py-0 text-xs shadow-none data-[size=sm]:h-7 dark:bg-transparent";

/** Which log of a host: its preparation, its agent, or one of its plugins, as in
 *  the output of an editor. Those that wrote something come first. */
export default function ChannelSelect({ log: { own, plugins, channel }, onChange }: { log: HostLog; onChange: (channel: string) => void }) {
    const t = useT();
    const ownName = (id: string) => t(id === "agent" ? "hostLog:channel.agent" : "hostLog:channel.preparation");
    const name = plugins.find((p) => p.id === channel)?.name ?? (own.includes(channel) ? ownName(channel) : "");
    const wrote = plugins.filter((p) => p.wrote > 0);
    const silent = plugins.filter((p) => p.wrote === 0);
    return (
        <Select value={channel} onValueChange={onChange}>
            <SelectTrigger size="sm" aria-label={t("hostLog:channel.label")} className={TRIGGER}>
                <SelectValue>{name}</SelectValue>
            </SelectTrigger>
            <SelectContent position="popper" align="end" className="max-h-100 min-w-56">
                <SelectGroup>
                    {own.map((id) => (
                        <SelectItem key={id} value={id} className="text-xs">
                            {ownName(id)}
                        </SelectItem>
                    ))}
                </SelectGroup>
                <Plugins title={t("hostLog:channel.wrote")} plugins={wrote} />
                <Plugins title={t("hostLog:channel.silent")} plugins={silent} grey />
            </SelectContent>
        </Select>
    );
}

function Plugins({ title, plugins, grey = false }: { title: string; plugins: readonly PluginChannel[]; grey?: boolean }) {
    const t = useT();
    if (plugins.length === 0) return null;
    return (
        <SelectGroup>
            <SelectSeparator />
            <SelectLabel>{title}</SelectLabel>
            {plugins.map((p) => (
                <SelectItem key={p.id} value={p.id} className={cn("text-xs", grey && "text-text-secondary")}>
                    {p.name}{" "}
                    {p.wrote > 0 && <span className="text-text-muted">{t("hostLog:channel.lines", { count: p.wrote })}</span>}
                </SelectItem>
            ))}
        </SelectGroup>
    );
}
