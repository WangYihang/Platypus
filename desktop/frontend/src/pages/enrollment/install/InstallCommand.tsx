import CopyBlock from "@/components/CopyBlock";
import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";

import { withLookOnly } from "./lookOnlyCommand";

/** The command to copy, with the option if it is chosen. */
export default function InstallCommand({ text, lookOnly }: { text: string; lookOnly: boolean }) {
    const t = useT();
    const command = lookOnly && text ? withLookOnly(text) : text;
    if (command === undefined) return <Alert tone="danger">{t("enrollment:lookOnly.unknown")}</Alert>;
    return <CopyBlock text={command} />;
}
