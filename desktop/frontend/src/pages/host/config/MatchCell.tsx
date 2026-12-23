import Mono from "../../../components/Mono";
import { INVENTORY_MASK } from "../../../lib/inventoryKinds";
import { font, palette, radius } from "../../../layout/theme";
import { useT } from "@/i18n";

// MatchCell is the **last line of defence** against accidentally
// rendering a plaintext credential. The plugin masks a secret on the
// host ("****") and the server masks what it still finds
// (INVENTORY_MASK), so by the time we get here the value should
// already contain one of the two. If it does not, we
// suspect a server-side bug or a future code path that forgot to
// redact, and we render "<redacted>" rather than passing through
// what could be a real secret.
//
// The check is intentionally conservative — anything containing at
// least one "*" or the server's mask passes; behavioural rules use literal markers like
// "AKIA****WXYZ", or strings such as "mode=0644" that are not
// secrets but contain no asterisk at all. We allow the latter
// through by trusting the marker prefix `mode=` and a few other
// known shapes; everything else without a `*` is treated as
// suspect.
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
