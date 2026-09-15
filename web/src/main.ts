import { createApp } from "vue";
import { createPinia } from "pinia";
import App from "./App.vue";
import AppIcon from "./components/AppIcon.vue";
import { router } from "./router";
import "./style.css";
import { useSession } from "./session";
const pinia = createPinia();
createApp(App).component("AppIcon", AppIcon).use(pinia).use(router).mount("#app");
window.addEventListener("session-expired", () => {
  useSession(pinia).user = null;
  if (!["/login", "/init"].includes(router.currentRoute.value.path))
    void router.replace("/login");
});
