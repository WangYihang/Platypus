// The desktop app shows these pages in a window that opens no second one:
// what would be a new tab goes to the system's browser. Wails puts its
// runtime on the window.
interface WailsWindow {
    runtime?: { BrowserOpenURL?: (url: string) => void };
}

export function openLinksInBrowser() {
    const open = (window as WailsWindow).runtime?.BrowserOpenURL;
    if (!open) return;
    document.addEventListener("click", (e) => {
        const link = (e.target as Element | null)?.closest?.<HTMLAnchorElement>("a[target=_blank]");
        if (!link) return;
        e.preventDefault();
        // Another scheme would start whatever program is registered for it.
        if (/^https?:$/.test(link.protocol)) open(link.href);
    });
}
