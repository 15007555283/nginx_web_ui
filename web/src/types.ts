export interface User {
  can_create_users: boolean;
  can_manage: boolean;
  id: string;
  username: string;
  created_at: string;
}
export interface RedirectRule {
  sort_order?: number;
  name?: string;
  path: string;
  target: string;
  preserve_query?: boolean;
}
export interface Site {
  sort_order?: number;
  id: string;
  name: string;
  primary_domain: string;
  domains: string[];
  type: "redirect" | "static";
  redirect_url: string;
  preserve_query: boolean;
  redirect_rules?: RedirectRule[];
  enabled: boolean;
  ssl: boolean;
  created_at: string;
  updated_at: string;
}
export type SiteInput = Pick<
  Site,
  "name" | "primary_domain" | "type" | "redirect_url" | "preserve_query" | "ssl"
> & { redirect_rules: RedirectRule[] };
export interface Command {
  skipped: boolean;
  command: string;
  exit_code: number;
  stdout: string;
  stderr: string;
  duration_ms: number;
  at: string;
}
export interface NginxStatus {
  local_mode: boolean;
  config_dir: string;
  config_count: number;
  auto_reload: boolean;
  last_test: Command | null;
}
export interface Audit {
  time: string;
  user: string;
  ip: string;
  action: string;
  target: string;
  success: boolean;
  error: string;
}
export interface AuditPage {
  items: Audit[];
  total: number;
  page: number;
  page_size: number;
}
export const dateTime = (s: string) =>
  new Date(s).toLocaleString("zh-CN", { hour12: false });
export const actionLabels: Record<string, string> = {
  LOGIN: "登录",
  LOGOUT: "退出",
  CREATE_USER: "新增用户",
  DELETE_USER: "删除用户",
  CHANGE_PASSWORD: "修改密码",
  CREATE_SITE: "创建站点",
  ADD_SITE_PATH: "添加站点路径",
  UPDATE_SITE_PATH: "编辑站点路径",
  DELETE_SITE_PATH: "删除站点路径",
  UPDATE_DEFAULT_REDIRECT: "编辑默认跳转",
  DELETE_DEFAULT_REDIRECT: "删除默认跳转",
  SYNC_SITES: "同步站点",
  UPDATE_SITE: "修改站点",
  DELETE_SITE: "删除站点",
  DELETE_CLOUDFLARE_DNS: "删除 Cloudflare 解析",
  ENABLE_SITE: "启用站点",
  DISABLE_SITE: "禁用站点",
  UPLOAD_SITE_ZIP: "部署 ZIP",
  NGINX_TEST: "检测配置",
  NGINX_RELOAD: "Reload",
  NGINX_RESTART: "Restart",
};
