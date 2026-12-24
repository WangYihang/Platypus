/**
 * Works with the hosts of a Platypus server (version 2): run commands, copy
 * files, read alerts.
 *
 *     const client = new Client();
 *     const host = await client.host("web-1");
 *     console.log((await host.exec("uname", "-r")).stdout);
 *
 * What has no call here is a method of client.api.
 */
export { Client, type ClientOptions } from "./client.ts";
export type { Alert, AlertFilter, Problem, ProblemFilter } from "./alerts.ts";
export type { Filter, FilterForMany } from "./filter.ts";
export type { CopyOptions, File, Host } from "./hosts.ts";
export type { Result, Task } from "./tasks.ts";
export type { Terminal } from "./terminal.ts";
export { Ambiguous, ApiError, ConnectionFailed, FilterError, isCode, NotRun, PlatypusError, TerminalError } from "./errors.ts";
export { pages } from "./api/http.ts";
export type { Answer, Request, Transport } from "./api/transport.ts";
/** What the operations of client.api take and return. Their names may change in a minor version. */
export type * as types from "./api/types.gen.ts";
