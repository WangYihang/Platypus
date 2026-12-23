import Mono from "../../../components/Mono";
import { INVENTORY_MASK } from "../../../lib/inventoryKinds";
import { font, palette, radius } from "../../../layout/theme";
import { useT } from "@/i18n";

// The last guard against showing a secret in clear. The plugin and the server mask what
// they find, so a value has a "*" or INVENTORY_MASK, or begins as one of the harmless ones
// below. Anything else is shown as "<redacted>".
const SAFE_PREFIXES = [
    "mode=",
    // i18n-ignore: Redis settings
    "no requirepass",
    // i18n-ignore: Redis settings
    "protected-mode no",
    "missing security.authorization",
    "PEM PRIVATE KEY",
    "ssh-rsa",
    "ssh-ed25519",
    "ssh-dss",
    "ecdsa-",
    "sk-",
];

function looksRedacted(value: string): boolean {
    if (value.includes("*") || value.includes(INVENTORY_MASK)) return true;
    return SAFE_PREFIXES.some((p) => value.startsWith(p));
}

interface Props {
    value: string;
}

export function MatchCell({ value }: Props) {
    const t = useT();
    const safe = looksRedacted(value);
    return (
        <span
            title={
                safe
                    ? value
                    : t("host:config.notRedacted")
            }
            style={{ display: "inline-block" }}
        >
            <Mono
                style={{
                    fontSize: font.size.xs,
                    color: safe ? palette.textSecondary : palette.danger,
                    background: palette.surfaceHover,
                    padding: "2px 6px",
                    borderRadius: radius.sm,
                    whiteSpace: "nowrap",
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    maxWidth: 320,
                    display: "inline-block",
                    verticalAlign: "middle",
                }}
            >
                {safe ? value : "<redacted>"}
            </Mono>
        </span>
    );
}

export default MatchCell;
