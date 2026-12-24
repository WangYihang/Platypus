import { useQuery } from "@tanstack/react-query";

import { lookupIpInfo, RemoteIpInfo } from "../lib/api";
import { countryFlag, ipAttribution } from "../lib/ipinfo";
import { qk } from "../lib/queryKeys";
import Mono from "./Mono";
import { Tooltip, TooltipContent, TooltipTrigger } from "./ui/tooltip";
import { font } from "@/layout/theme";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/cn";
import { useT } from "@/i18n";

// IpInfo mirrors the Go-side ipinfo.Info struct serialised by the
// API. All geo fields are optional — they only get populated for
// public addresses that ip2region recognises.
export type IpInfo = RemoteIpInfo;

interface Props {
    addr: string;
    info?: IpInfo | null;
    // When true and `info` is not provided, fall back to a server
    // lookup via /api/v1/ipinfo. List endpoints already inline
    // *_info on each row (cheap), so this is reserved for one-off
    // sites like InfoTab.public_ip where there's no enclosing list
    // payload.
    fetchInfo?: boolean;
    /** One line for the address, one for the place and ISP, each cut where
     *  it is too long: for a table. */
    stacked?: boolean;
}

// Attribution is the place and the ISP in one line. Where it is too
// narrow for both, the ISP is cut first.
function Attribution({ info, className }: { info?: RemoteIpInfo; className?: string }) {
    const { place, isp, text } = ipAttribution(info);
    if (!text) return null;
    return (
        <span className={cn("flex min-w-0 text-xs text-text-secondary", className)}>
            {place && <span className="max-w-full shrink-0 truncate">{place}</span>}
            {isp && (
                <span className="truncate">
                    {place && <span className="whitespace-pre"> · </span>}
                    {isp}
                </span>
            )}
        </span>
    );
}

// RemoteAddr shows an address with its flag, class, place and ISP as far as they are known;
// the tooltip has all of it.
export default function RemoteAddr({ addr, info, fetchInfo, stacked }: Props) {
    const t = useT();
    // Hooks must run unconditionally — gate on `enabled` instead of
    // an early return so the rules-of-hooks linter is happy when the
    // empty-addr branch below short-circuits.
    const lookup = useQuery({
        queryKey: qk.ipInfo(addr),
        queryFn: () => lookupIpInfo(addr),
        enabled: Boolean(fetchInfo && !info && addr),
        staleTime: 5 * 60_000,
        gcTime: 30 * 60_000,
    });

    if (!addr) return <>—</>;

    const resolved = info ?? lookup.data ?? undefined;
    const flag = countryFlag(resolved?.country_code);

    let badge: string | null = null;
    if (resolved?.is_loopback) badge = t("common:address.loopback");
    else if (resolved?.is_private) badge = t("common:address.private");

    const trigger = (
        <span
            // Inline-flex so the trigger keeps Mono baseline alignment
            // inside table cells and DataList rows; the Radix tooltip
            // primitive forwards refs through `asChild` so the span is
            // the actual hover target.
            className={cn(
                "inline-flex max-w-full cursor-default flex-wrap items-center gap-x-1.5",
                stacked && "md:max-w-60",
            )}
        >
            <span className={"inline-flex max-w-full min-w-0 items-center gap-1.5"}>
                {flag && (
                    <span aria-hidden style={{ fontSize: font.size.base }}>
                        {flag}
                    </span>
                )}
                <span className={cn("min-w-0", stacked ? "truncate" : "wrap-anywhere")}>
                    <Mono>{addr}</Mono>
                </span>
            </span>
            {badge ? <Badge>{badge}</Badge> : <Attribution info={resolved} className={stacked ? "w-full" : undefined} />}
        </span>
    );

    return (
        <Tooltip>
            <TooltipTrigger asChild>{trigger}</TooltipTrigger>
            <TooltipContent
                side="top"
                align="start"
                // Override the default tooltip styling: this content
                // is a multi-line card, not a one-liner label.
                className="max-w-[320px] rounded-md border bg-popover px-3 py-2 text-popover-foreground shadow-md"
            >
                <RemoteAddrTooltipBody addr={addr} info={resolved} flag={flag} />
            </TooltipContent>
        </Tooltip>
    );
}

function RemoteAddrTooltipBody({
    addr,
    info,
    flag,
}: {
    addr: string;
    info?: IpInfo;
    flag?: string;
}) {
    const t = useT();
    const { place, isp } = ipAttribution(info);
    const classLabel = info?.is_loopback
        ? t("common:address.loopbackLong")
        : info?.is_private
          ? t("common:address.privateLong")
          : "";
    return (
        <div className="flex flex-col gap-1.5 text-xs">
            <div className="flex items-center gap-1.5 font-mono text-xs break-all">
                {flag && <span aria-hidden>{flag}</span>}
                <span>{addr}</span>
            </div>
            {(info?.version || classLabel) && (
                <div className="flex flex-wrap items-center gap-1.5">
                    {/* i18n-ignore: IPv4 */}
                    {info?.version && <Badge>IPv{info.version}</Badge>}
                    {classLabel && <Badge>{classLabel}</Badge>}
                </div>
            )}
            {(place || isp) && (
                <div className="flex flex-col gap-0.5 text-text-secondary">
                    {place && <div>{place}</div>}
                    {isp && (
                        <div>
                            <span className="text-text-muted">ISP </span>
                            {isp}
                        </div>
                    )}
                </div>
            )}
            {!info && (
                <div className="text-text-muted">{t("common:address.unknown")}</div>
            )}
        </div>
    );
}
