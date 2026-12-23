// The colours, sizes and radii of the site are the web UI's own: the @theme
// block of its style.css, as custom properties.
import { read } from "./data.ts";
import { must } from "./util.ts";

const css = read("desktop/frontend/src/style.css");
const theme = must(css.match(/@theme static \{([\s\S]*?)\n\}/)?.[1], "@theme in style.css").replace(/\/\*[\s\S]*?\*\//g, "");
export const tokens = `:root{${theme.split(";").map((d) => d.trim()).filter((d) => d.startsWith("--") && !d.includes("*")).join(";")}}`;
