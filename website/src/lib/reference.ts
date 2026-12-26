// The API reference of each version, from the docs/swagger.json of its tag.
import path from "node:path";
import { type Group, type Spec, readReference } from "@/lib/apiReference";
import { read } from "./data.ts";
import type { Version } from "./data.ts";
import { hasReference, referenceUrl, rootOf, versions } from "./guides.ts";
import type { Lang } from "./i18n.ts";

const references = new Map(versions.filter(hasReference).map((v) => {
    const spec = JSON.parse(read(path.join(rootOf(v), "docs/swagger.json"))) as Spec;
    const groups = readReference(spec), shown = groups.reduce((n, g) => n + g.operations.length, 0);
    return [v.id, { groups, shown, left: Object.values(spec.paths).reduce((n, methods) => n + Object.keys(methods).length, 0) - shown }];
}));
/** Nothing for a release whose description has no groups, examples and permissions yet. */
export const referenceOf = (v: Version) => references.get(v.id);

/** The page of a group in another version, or what comes closest to it. */
export const groupIn = (v: Version, group?: string) =>
    referenceUrl(v, referenceOf(v)?.groups.some((g) => g.id === group) ? group : undefined);

export type ReferenceProps = { version: Version; group?: Group };
/** The pages of the reference, for getStaticPaths: the overview has no group. */
export const referencePaths = () => versions.flatMap((version) => {
    const all = referenceOf(version)?.groups;
    return all ? [undefined, ...all].map((group) => ({ params: { version: version.path.replace(/^docs\/?/, "") || undefined, group: group?.id }, props: { version, group } })) : [];
});

const english = {
    title: "API reference",
    intro: "Every route of the REST API, with what it takes, what it answers and an example. It is made from the source code of the server, which its tests hold it against.",
    guide: "How to get a token, errors, paging and limits", sdk: "Clients for Python, Go and TypeScript",
    variables: "In the examples, $SERVER is the address of the server and $TOKEN an access token. $PROJECT, $HOST and $AGENT are the IDs of a project, a host and its agent: a host has both. In the other languages, client and host are made as the guide shows.",
    others: "The clients can call every other operation, too, by its name, such as list_hosts.",
    left: "{n} more routes serve only a page of the web UI and may change in any version. They are not shown here; in swagger.yaml they have x-web-ui.",
    file: "The description for tools (Swagger 2.0)", count: (n: number) => (n === 1 ? "1 route" : `${n} routes`), routes: "Routes on this page", name: "Operation",
    needs: "Needs", nobody: "Nothing: no token, no session", signedIn: "A session or an access token", session: "The session of a signed-in user; an access token cannot call it", administrator: "an administrator", token: "with a session or an access token",
    parameters: "Parameters", body: "Body", optionalBody: "may be left out", example: "Example", answers: "Answer", errors: "Errors", required: "required", optional: "may be missing", nullable: "or null", values: "One of", also: "Also has",
    comma: ", ", semicolon: "; ", listComma: ", ",
    in: { path: "in the path", query: "in the query", header: "header" },
};
const chinese: typeof english = {
    title: "API 参考",
    intro: "REST API 的每个接口：需要什么参数、返回什么，以及一个示例。内容由服务端源代码生成，并由服务端的测试核对。接口说明只有英文。",
    guide: "如何获取令牌，以及错误、分页和限制", sdk: "Python、Go 和 TypeScript 客户端",
    variables: "示例中，$SERVER 是服务端地址，$TOKEN 是访问令牌；$PROJECT、$HOST 和 $AGENT 分别是项目、主机和主机上 agent 的 ID，后两个都可以从主机信息中查到。其他语言的示例中，client 和 host 的创建方法见客户端说明。",
    others: "其他操作也都可以通过客户端按名称调用，例如 list_hosts。",
    left: "另有 {n} 个接口只供网页界面使用，任何版本都可能改动。这里没有列出，它们在 swagger.yaml 中标有 x-web-ui。",
    file: "供工具使用的接口描述（Swagger 2.0）", count: (n: number) => `${n} 个接口`, routes: "本页接口", name: "操作名称",
    needs: "需要", nobody: "无：不需要令牌，也不需要登录", signedIn: "已登录的会话或访问令牌", session: "已登录用户的会话；访问令牌不能调用", administrator: "管理员", token: "可用会话或访问令牌",
    parameters: "参数", body: "请求体", optionalBody: "可以省略", example: "示例", answers: "返回", errors: "错误", required: "必填", optional: "可能没有", nullable: "或 null", values: "可选值", also: "另有字段",
    comma: "，", semicolon: "；", listComma: "、",
    in: { path: "路径参数", query: "查询参数", header: "请求头" },
};
export type ReferenceWords = typeof english;
export const words = (lang: Lang): ReferenceWords => (lang === "en" ? english : chinese);
