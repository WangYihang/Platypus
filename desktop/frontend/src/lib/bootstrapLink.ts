// The server prints a one-time first-admin link on its first start:
// https://<host>/#bootstrap=<secret>. The secret rides in the URL
// fragment, which browsers never send to the server, so it stays out
// of access logs. readBootstrapSecret picks it up for the Login page
// and strips it from the address bar.

const PREFIX = "bootstrap=";

// bootstrapSecretFromHash returns the secret in a "#bootstrap=<secret>"
// fragment, or null.
export function bootstrapSecretFromHash(hash: string): string | null {
    const h = hash.startsWith("#") ? hash.slice(1) : hash;
    if (!h.startsWith(PREFIX)) return null;
    const secret = decodeURIComponent(h.slice(PREFIX.length)).trim();
    return /^[0-9A-Za-z_-]+$/.test(secret) ? secret : null;
}

// readBootstrapSecret reads the secret from the current location once
// and removes the fragment so it is not bookmarked or shared.
export function readBootstrapSecret(): string | null {
    if (typeof window === "undefined") return null;
    const secret = bootstrapSecretFromHash(window.location.hash);
    if (secret) {
        const { pathname, search } = window.location;
        window.history.replaceState(window.history.state, "", pathname + search);
    }
    return secret;
}

// initialBootstrapSecret is the Login form's starting secret: the link's
// secret, or "" (always "" when re-authenticating a pinned server).
export function initialBootstrapSecret(pinned: boolean): string {
    if (pinned) return "";
    return readBootstrapSecret() ?? "";
}
