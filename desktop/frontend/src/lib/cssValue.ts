// cssValue returns the computed value of a token from layout/theme.ts
// ("var(--color-info)" → "#7ab7ff"), for code that cannot take a CSS
// variable: xterm and the host map draw on a canvas and parse colours and
// fonts themselves. Call it when the component mounts, not when the
// module loads: the stylesheet may not be there yet.
export function cssValue(token: `var(--${string})`): string {
    return getComputedStyle(document.documentElement).getPropertyValue(token.slice(4, -1)).trim();
}
