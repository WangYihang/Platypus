import StatusPill from "@/components/StatusPill";
import type { PublisherStatus } from "@/lib/api/agents/plugins";

// PublisherBadge says who signed a plugin, as the server judges the
// key (#475): the system key, a key a server admin trusts, a key the
// configured marketplace lists for the plugin, or an unknown key.

const TONE: Record<PublisherStatus, "info" | "success" | "neutral" | "warning"> = {
    system: "info",
    trusted: "success",
    marketplace: "neutral",
    unknown: "warning",
};

const LABEL: Record<PublisherStatus, string> = {
    system: "system",
    trusted: "trusted publisher",
    marketplace: "marketplace",
    unknown: "unknown publisher",
};

const MEANING: Record<PublisherStatus, string> = {
    system: "Signed by the Platypus system key built into the server.",
    trusted: "Signed by a key a server admin trusts.",
    marketplace: "Signed by the key the configured marketplace lists for this plugin.",
    unknown:
        "Signed by a key the server does not trust. New installs from it are refused unless a server admin trusts it or allows unknown publishers.",
};

export function publisherMeaning(status: PublisherStatus): string {
    return MEANING[status];
}

export default function PublisherBadge({ status, keyID }: { status?: PublisherStatus; keyID?: string }) {
    const s = status ?? "unknown";
    return (
        <span
            data-testid="publisher-badge"
            data-status={s}
            title={keyID ? `${MEANING[s]} Key ${keyID}.` : MEANING[s]}
        >
            <StatusPill tone={TONE[s]}>{LABEL[s]}</StatusPill>
        </span>
    );
}
