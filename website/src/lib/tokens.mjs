// The colours, sizes and radii of the site are the web UI's own: the @theme
// block of its style.css, as custom properties.
import { readFileSync } from "node:fs";
import path from "node:path";

const css = readFileSync(path.resolve(process.cwd(), "../desktop/frontend/src/style.css"), "utf8");
const theme = css.match(/@theme static \{([\s\S]*?)\n\}/)[1].replace(/\/\*[\s\S]*?\*\//g, "");
export const tokens = `:root{${theme.split(";").map((d) => d.trim()).filter((d) => d.startsWith("--") && !d.includes("*")).join(";")}}`;
