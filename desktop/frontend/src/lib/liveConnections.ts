// The server takes WebSockets (terminals, live updates) only from pages it
// served itself, unless it runs with --dev. The desktop app and a web UI on
// another host are not such pages. A browser does not say why a WebSocket
// failed, so this is the likely reason, to use once one did.

import { t } from "@/i18n";

/** What to tell when the server at url refused a WebSocket; null when this page is its own. */
export function foreignPage(url: string): string | null {
    const server = new URL(url).origin;
    if (server === window.location.origin) return null;
    return t("common:ownPageOnly", { server });
}
