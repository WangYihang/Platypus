import { chooseLanguage } from "./install/language";

/** Each language has a world of its own, and only that one is loaded. */
const WORLDS = { en: () => import("./worlds/shop/open"), zh: () => import("./worlds/group/open") };

// What reads the world as it loads comes after it. No await here: a build of one file has none.
void WORLDS[chooseLanguage()]().then(() => import("./install/begin"));
