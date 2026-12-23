import type { PublisherStatus } from "@/lib/api/agents/plugins";
import { Badge } from "@/components/ui/badge";
import { useT } from "@/i18n";

// PublisherBadge says who signed a plugin, as the server judges the
// key (#475): the system key, a key a server admin trusts, a key the
// configured marketplace lists for the plugin, or an unknown key.

const TONE: Record<PublisherStatus, "info" | "success" | "neutral" | "warning"> = {
    system: "info",
    trusted: "success",
    marketplace: "neutral",
    unknown: "warning",
};


export default function PublisherBadge({ status, keyID }: { status?: PublisherStatus; keyID?: string }) {
    const t = useT();
    const s = status ?? "unknown";
    return (
        <span
            data-testid="publisher-badge"
            data-status={s}
            title={
                keyID
                    ? t("plugins:publisher.meaningAndKey", { meaning: t(`plugins:publisher.meaning.${s}`), id: keyID })
                    : t(`plugins:publisher.meaning.${s}`)
            }
        >
            <Badge tone={TONE[s]}>{t(`plugins:publisher.label.${s}`)}</Badge>
        </span>
    );
}
