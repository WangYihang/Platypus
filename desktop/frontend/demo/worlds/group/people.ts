import type { Person } from "../../world/people";

/** 信息中心, runs the hosts. */
export const CHEN: Person = { id: "user-chensy", name: "chensy", fullName: "陈思远", role: "admin", account: "chensy", ip: "10.10.2.15", computer: "xxzx-015", key: "SHA256:b7VxQe2LmTz9RkWc4JpYh0NdUs6GaFi3EoXr8KtMn1A" };
/** 信息中心, looks after the systems and brings out new versions. */
export const LI: Person = { id: "user-liwj", name: "liwj", fullName: "李文静", role: "operator", account: "deploy", ip: "10.10.2.18", computer: "xxzx-018", key: "SHA256:Yp4Nc8HsKv1WtGz6RbLx3JqMd9EfUa7ToCi5XnQk0Zw" };
/** 生产基地, for the computers of the workshop: no account on Linux. */
export const ZHAO: Person = { id: "user-zhaolx", name: "zhaolx", fullName: "赵立新", role: "operator", account: "", ip: "10.20.2.11", computer: "", key: "" };
/** 内部审计, only looks. */
export const ZHOU: Person = { id: "user-zhoum", name: "zhoum", fullName: "周敏", role: "viewer", account: "", ip: "10.10.2.42", computer: "", key: "" };
