import { createRouter, createWebHistory } from 'vue-router'
import IndexPage from '@/pages/IndexPage.vue'

export const router = createRouter({
  // the Go server serves the app for every path under /app/
  history: createWebHistory('/app/'),
  routes: [
    { path: '/', name: 'index', component: IndexPage },
    { path: '/t/', name: 'tags', component: () => import('@/pages/TagsPage.vue') },
    {
      path: '/t/:name/',
      name: 'tag',
      component: () => import('@/pages/TagPage.vue'),
      props: true,
    },
    { path: '/:rest(.*)*', name: 'not-found', component: () => import('@/pages/NotFoundPage.vue') },
  ],
  scrollBehavior: (_to, _from, saved) => saved ?? { top: 0 },
})
