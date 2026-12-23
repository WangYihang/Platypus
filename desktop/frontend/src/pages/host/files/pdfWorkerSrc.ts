// The URL of the pdf.js worker. Only `?url` makes Vite emit it; `new URL(…,
// import.meta.url)` into node_modules does not work at runtime. It is a module of its own
// so that vitest can replace it.
import workerUrl from "pdfjs-dist/build/pdf.worker.min.mjs?url";
export default workerUrl;
