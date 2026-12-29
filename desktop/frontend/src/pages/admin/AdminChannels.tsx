import PageShell from "@/components/PageShell";
import { Alert } from "@/components/ui/alert";
import { ALL_PROJECTS } from "@/lib/api";
import AccountHint from "@/pages/alerts/AccountHint";
import ChannelTable from "@/pages/alerts/ChannelTable";
import { useT } from "@/i18n";
import { listWords } from "@/lib/listWords";
import { useAlertChannels } from "@/lib/queries/alerts";

// /admin/channels has the channels of the whole server.
export default function AdminChannels() {
    const t = useT();
    return (
        <PageShell title={t("layout:nav.serverChannels")} subtitle={t("alerts:serverChannels.subtitle")}>
            <OldBot />
            <AccountHint />
            <Alert title={t("alerts:channels.how")}>
                <ul className="list-disc pl-4">
                    <li>{t("alerts:serverChannels.what")}</li>
                    <li>{t("alerts:serverChannels.mutes")}</li>
                    <li>{t("alerts:channels.howOften")}</li>
                    <li>{t("alerts:channels.retries")}</li>
                    <li>{t("alerts:serverChannels.seen")}</li>
                </ul>
            </Alert>
            <ChannelTable projectID={ALL_PROJECTS} />
        </PageShell>
    );
}

// OldBot is there while the server has settings of the removed Feishu bot.
function OldBot() {
    const t = useT();
    const settings = useAlertChannels(ALL_PROJECTS).data?.old_bot_settings;
    if (!settings) return null;
    return (
        <Alert tone="warning" title={t("alerts:serverChannels.oldBot")}>
            {t("alerts:serverChannels.oldBotWhat", { settings: listWords(settings) })}
        </Alert>
    );
}
