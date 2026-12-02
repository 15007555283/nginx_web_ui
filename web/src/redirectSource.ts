import type { Site } from "./types";

// 来源只按路径匹配，保留原始路径交给服务端校验，避免自动解码或折叠路径。
export function splitRedirectSource(input: string) {
  const source = input.trim().replace(/^https?:\/\//i, "");
  const address = source.split(/[?#]/, 1)[0];
  const slash = address.indexOf("/");
  if (slash >= 0) {
    return { domain: address.slice(0, slash).toLowerCase(), path: address.slice(slash) };
  }
  // 只填域名表示默认跳转，域名后直接跟查询参数或锚点时指向根路径。
  return { domain: address.toLowerCase(), path: address !== "" && address !== source ? "/" : "" };
}

export function redirectRulePath(input: string, site: Site) {
  const source = input.trim();
  const { domain, path } = splitRedirectSource(source);
  if (source.startsWith("/")) return path;
  if (domain && (domain === site.primary_domain || site.domains?.includes(domain))) return path || "/";
  throw new Error("来源路径请填写以 / 开头的路径，或粘贴本站域名下的链接");
}
