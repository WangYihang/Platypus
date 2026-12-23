import type { ComponentProps } from "react";

import OptionSelect from "@/components/OptionSelect";
import { LANGUAGES, type Language, setLanguage, useLanguage } from "@/i18n";

const OPTIONS = Object.entries(LANGUAGES).map(([value, label]) => ({ value, label }));

/** Changes the language at once; it is remembered in this browser. */
export default function LanguageSelect(trigger: Omit<ComponentProps<typeof OptionSelect>, "value" | "onChange" | "options">) {
    const language = useLanguage();
    return <OptionSelect {...trigger} value={language} onChange={(v) => void setLanguage(v as Language)} options={OPTIONS} />;
}
