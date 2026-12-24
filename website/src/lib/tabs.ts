// Code blocks that follow each other directly, each in another of these
// languages, become tabs. Markdown has no word for tabs: on GitHub, and here
// without a script, the blocks stand below each other.
const LANGUAGES: Record<string, string> = { curl: "curl", python: "Python", go: "Go", ts: "TypeScript", "platypus-cli": "platypus-cli" };
const KEY = "platypus-code-language";

export function codeTabs(root: ParentNode, label: string) {
    const groups: HTMLElement[][] = [];
    for (const pre of root.querySelectorAll<HTMLElement>("pre[data-language]")) {
        if (!LANGUAGES[pre.dataset.language!]) continue;
        const last = groups.at(-1);
        if (last?.at(-1) === pre.previousElementSibling && !last.some((x) => x.dataset.language === pre.dataset.language)) last.push(pre);
        else groups.push([pre]);
    }
    const tabs = groups.filter((g) => g.length > 1).map((blocks) => {
        const bar = document.createElement("div");
        bar.className = "code-tabs";
        bar.setAttribute("role", "group");
        bar.setAttribute("aria-label", label);
        const buttons = blocks.map((pre) => {
            const button = document.createElement("button"), language = pre.dataset.language!;
            button.type = "button";
            button.textContent = LANGUAGES[language]!;
            button.addEventListener("click", () => {
                // The blocks above change their height; the clicked one stays where it is.
                const before = bar.getBoundingClientRect().top;
                show(language);
                scrollBy({ top: bar.getBoundingClientRect().top - before, behavior: "instant" });
                try { localStorage.setItem(KEY, language); } catch { /* storage is off */ }
            });
            bar.append(button);
            return button;
        });
        blocks[0]!.before(bar);
        return { blocks, buttons };
    });
    const show = (language: string) => {
        for (const { blocks, buttons } of tabs) {
            const chosen = Math.max(0, blocks.findIndex((pre) => pre.dataset.language === language));
            blocks.forEach((pre, i) => { pre.hidden = i !== chosen; });
            buttons.forEach((b, i) => b.setAttribute("aria-pressed", String(i === chosen)));
        }
    };
    let saved = "";
    try { saved = localStorage.getItem(KEY) ?? ""; } catch { /* storage is off */ }
    show(saved);
    // The page is shorter with tabs, so the browser went to the wrong place.
    if (tabs.length && location.hash) document.getElementById(decodeURIComponent(location.hash.slice(1)))?.scrollIntoView();
}
