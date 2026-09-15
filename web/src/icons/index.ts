import { addCollection } from "@iconify/vue/offline";
import icons from "./lucide.json";

// 仅打包当前使用的图标，部署后无需请求外部图标服务。
addCollection(icons);
