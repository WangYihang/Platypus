type Language = "en" | "zh";

/** Of ?lang=, for a link from a page in that language; else the first one of the browser that is here. */
export function chooseLanguage(): Language {
    const asked = [new URLSearchParams(location.search).get("lang") ?? "", ...navigator.languages].map((l) => l.slice(0, 2)).find((l): l is Language => l === "en" || l === "zh") ?? "en";
    localStorage.setItem("platypus.lang", asked === "zh" ? "zh-CN" : "en-US");
    return asked;
}
