import { createRouter, createWebHistory } from "vue-router";
import { useSession } from "./session";
import { APIError } from "./api";
export const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: "/init",
      component: () => import("./views/AuthView.vue"),
      meta: { title: "初始化" },
    },
    {
      path: "/login",
      component: () => import("./views/AuthView.vue"),
      meta: { title: "登录" },
    },
    {
      path: "/",
      component: () => import("./views/Dashboard.vue"),
      meta: { title: "Dashboard", subtitle: "站点概览与近期操作" },
    },
    {
      path: "/sites",
      component: () => import("./views/Sites.vue"),
      meta: { title: "站点管理", subtitle: "管理 HTTP 跳转与静态网站" },
    },
    {
      path: "/nginx",
      component: () => import("./views/Nginx.vue"),
      meta: { title: "Nginx 管理", subtitle: "检测配置并应用服务变更" },
    },
    {
      path: "/users",
      component: () => import("./views/Users.vue"),
      meta: { title: "用户管理", subtitle: "所有用户拥有相同的管理权限" },
    },
    {
      path: "/audit",
      component: () => import("./views/Audit.vue"),
      meta: { title: "操作日志", subtitle: "追踪管理操作与执行结果" },
    },
    { path: "/:pathMatch(.*)*", redirect: "/" },
  ],
});

router.beforeEach(async (to) => {
  const session = useSession();
  try {
    if (session.initialized === null) await session.status();
    if (!session.initialized) return to.path === "/init" ? true : "/init";
    if (to.path === "/init") return "/login";
    if (to.path === "/login") return session.user ? "/" : true;
    if (!session.user) await session.me();
    return true;
  } catch (e) {
    if (e instanceof APIError && e.status === 401) return "/login";
    // 服务异常仍展示登录页及其错误提示，避免首屏空白。
    return to.path === "/login" ? true : "/login";
  }
});
