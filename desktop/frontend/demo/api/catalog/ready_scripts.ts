// The scripts that come with the server, from its own files.

import type * as api from "@/lib/api/schema.gen";

import catalog from "../../../../../internal/readyscripts/catalog.json";

const texts = import.meta.glob<string>("../../../../../internal/readyscripts/scripts/*.sh", { query: "?raw", import: "default", eager: true });
const textOf = (id: string) => Object.entries(texts).find(([file]) => file.endsWith(`/${id}.sh`))![1];

export const READY: api.ReadyScript[] = catalog.map((s) => ({ ...s, text: textOf(s.id) }));
