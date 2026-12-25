import type { ComponentProps } from "react";

import OptionSelect from "@/components/OptionSelect";
import { LANGUAGE_OPTIONS, type Language, setLanguage, useLanguage } from "@/i18n";

/** Changes the language at once; it is remembered in this browser. */
export default function LanguageSelect(trigger: Omit<ComponentProps<typeof OptionSelect>, "value" | "onChange" | "options">) {
    const language = useLanguage();
    return <OptionSelect {...trigger} value={language} onChange={(v) => void setLanguage(v as Language)} options={LANGUAGE_OPTIONS} />;
}
