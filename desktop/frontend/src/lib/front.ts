import { createContext, useContext } from "react";

// Of two hosts side by side, the front one has the address, the title and
// the shortcuts. Everything outside of them is in front.
const Front = createContext(true);

export const FrontProvider = Front.Provider;
export const useFront = () => useContext(Front);

/** The element around the front host has it, for what looks into the page. */
export const FRONT_ATTRIBUTE = "data-front";
