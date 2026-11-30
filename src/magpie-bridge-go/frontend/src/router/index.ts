import { createRouter, createWebHistory } from 'vue-router'
import { basePath } from '@/api'

// 所有子页面都通过 / 路径下的 ?view= 查询参数切换，
// 避免 /directory、/logs 等独立子路径产生真实的历史记录，从而被浏览器后退切页。
// 为兼容旧式直达链接（/directory、/logs），做重定向到对应的 /?view=xxx。
const router = createRouter({
  history: createWebHistory(basePath),
  routes: [
    {
      path: '/',
      name: 'view',
      component: () => import('@/views/ViewSwitcher.vue'),
    },
    { path: '/directory', redirect: { path: '/', query: { view: 'directory' } } },
    { path: '/logs', redirect: { path: '/', query: { view: 'logs' } } },
    { path: '/settings', redirect: { path: '/', query: { view: 'settings' } } },
  ],
})

export default router
