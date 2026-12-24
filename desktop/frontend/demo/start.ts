import { chooseLanguage } from "./install/language";

chooseLanguage();
// What reads the world as it loads comes after it. No await here: a build of one file has none.
void import("./worlds/shop/open").then(() => import("./install/begin"));
