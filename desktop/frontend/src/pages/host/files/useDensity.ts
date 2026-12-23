import { usePreference, type PreferenceDefs } from "../../../lib/preferences";

// The density of the file lists, which is the global preference `ui.density`.

export type Density = PreferenceDefs["ui.density"];

export function useDensity(): [Density, (next: Density) => void] {
    const [value, setValue] = usePreference("ui.density");
    return [value, setValue];
}
