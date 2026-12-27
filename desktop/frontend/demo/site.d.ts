// website/site.config.ts looks for it; there is none in a browser.
declare var process: { env: Record<string, string | undefined> } | undefined;
