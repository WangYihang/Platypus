/** ?lang=zh or ?lang=en, for a link from a page in that language. */
export function chooseLanguage() {
    const asked = new URLSearchParams(location.search).get("lang");
    if (asked) localStorage.setItem("platypus.lang", asked.startsWith("zh") ? "zh-CN" : "en-US");
}
