import {
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";

// Backend ships these names in IssueInstallResponse.install_commands
// (see internal/api/install_downloaders.go). Keys here are the source
// of truth for what the dropdown can show; missing keys in
// install_commands hide that row automatically.
const DISPLAY_LABELS: Record<string, string> = {
    curl: "curl",
    wget: "wget",
    python3: "python3",
    php: "php",
    ruby: "ruby",
    fetch: "fetch (FreeBSD)",
    "ftp-openbsd": "ftp (OpenBSD)",
    "ftp-netbsd": "ftp (NetBSD)",
    powershell: "PowerShell (Windows PS 5.1+)",
};

// The API still ships a pwsh (PowerShell 7+) one-liner, but the picker
// does not offer it: the PowerShell 5.1 command runs on 7+ too and is
// the one that can carry the server's CA, so it is the single Windows
// choice. Hidden keys are kept out of the ordered list and the
// unknown-key fallback alike.
const HIDDEN = new Set<string>(["pwsh"]);

// Per-OS-family ordering. The first entry is the family default —
// matches the server's defaultCmd selection so the picker opens on
// the same one-liner the legacy install_command field carries.
const UNIX_ORDER = ["curl", "wget", "python3", "php", "ruby", "fetch", "ftp-openbsd", "ftp-netbsd"];
const WINDOWS_ORDER = ["powershell"];

export function downloaderOrder(targetOS?: string): string[] {
    return isWindowsTarget(targetOS) ? WINDOWS_ORDER : UNIX_ORDER;
}

export function defaultDownloader(targetOS?: string): string {
    return isWindowsTarget(targetOS) ? "powershell" : "curl";
}

function isWindowsTarget(targetOS?: string): boolean {
    return (targetOS ?? "").toLowerCase() === "windows";
}

interface Props {
    value: string;
    onChange: (next: string) => void;
    // Names available in the current install_commands map. We
    // intersect with DISPLAY_LABELS / family order so a server that
    // ships a new downloader we don't yet have a label for still
    // shows the raw key rather than disappearing entirely.
    available: string[];
    targetOS?: string;
}

// DownloaderPicker is the dropdown the wizard's RunStep renders above
// the install one-liner code block. Lets the operator switch between
// curl / wget / python3 / etc. without re-issuing the (single-use)
// install token. The same picker is reused by IssuedInstallDialog.
export default function DownloaderPicker({ value, onChange, available, targetOS }: Props) {
    const t = useT();
    const order = downloaderOrder(targetOS);
    const ordered = [
        ...order.filter((k) => available.includes(k)),
        // Surface server-side downloaders we don't have an explicit
        // order entry for at the bottom — keeps the picker honest if
        // the server adds one ahead of the FE. Hidden keys (e.g. pwsh)
        // stay out even when the server ships them.
        ...available.filter((k) => !order.includes(k) && !HIDDEN.has(k)),
    ];
    return (
        <Select value={value} onValueChange={onChange}>
            <SelectTrigger size="sm" aria-label={t("enrollment:issued.downloader")} style={{ minWidth: 200 }} data-testid="downloader-picker">
                <SelectValue />
            </SelectTrigger>
            <SelectContent>
                {ordered.map((k) => (
                    <SelectItem key={k} value={k}>
                        {DISPLAY_LABELS[k] ?? k}
                    </SelectItem>
                ))}
            </SelectContent>
        </Select>
    );
}

// Bundle one-liner templates used to live here as `bundleOneLinerFor`,
// duplicating the per-tool insecure-flag conventions from the BE
// registry (`internal/api/install_downloaders.go`). They now ship in
// the install-token API response as `bundle_commands` /
// `bundle_commands_strict`, so the FE just selects from those maps.
// The single-source-of-truth lives server-side; new downloaders are
// added once.
