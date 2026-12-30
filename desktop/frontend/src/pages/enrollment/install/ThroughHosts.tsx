import { useState } from "react";

import OptionSelect from "@/components/OptionSelect";
import RelativeTime from "@/components/RelativeTime";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { IssueInstallResponse } from "@/lib/api";

import InstallCommand from "./InstallCommand";

// ThroughHosts is the command for a new host that does not reach the server:
// it installs the agent through a host that does (#595).
export default function ThroughHosts({ result, lookOnly }: { result: IssueInstallResponse; lookOnly: boolean }) {
    const t = useT();
    const ways = result.through_hosts ?? [];
    const [address, setAddress] = useState(ways[0]?.address ?? "");
    const way = ways.find((w) => w.address === address) ?? ways[0];
    if (!way) return null;
    return (
        <details className="min-w-0 text-sm">
            <summary className="cursor-pointer font-medium">{t("enrollment:through.title")}</summary>
            <div className="mt-2 grid gap-2">
                <p className="text-xs text-text-muted">
                    {t("enrollment:through.what")}
                    {t("common:space")}
                    {result.through_expires_at && (
                        <Trans k="enrollment:through.until" parts={{ time: <RelativeTime value={result.through_expires_at} /> }} />
                    )}
                </p>
                <OptionSelect
                    aria-label={t("enrollment:through.host")}
                    size="sm"
                    value={way.address}
                    options={ways.map((w) => ({ value: w.address, label: `${w.hostname} · ${w.address}` }))}
                    onChange={setAddress}
                />
                <InstallCommand text={way.command} lookOnly={lookOnly} />
            </div>
        </details>
    );
}
