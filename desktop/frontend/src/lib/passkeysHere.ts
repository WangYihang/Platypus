import { inDesktopApp } from "@/platform/desktop";

/** Why this page itself cannot use passkeys, if so. They belong to the name in
 *  the address bar, so the page must come from the server. */
export function noPasskeysHere(serverURL: string | undefined): "app" | "insecure" | "browser" | undefined {
    if (inDesktopApp() || !serverURL || new URL(serverURL).host !== location.host) return "app";
    if (!window.isSecureContext) return "insecure";
    return "PublicKeyCredential" in window ? undefined : "browser";
}

export const passkeysWorkHere = (serverURL: string | undefined) => noPasskeysHere(serverURL) === undefined;
