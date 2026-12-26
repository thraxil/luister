import { createRouter, createWebHistory, type RouteLocationNormalized } from 'vue-router'
import IndexPage from '@/pages/IndexPage.vue'

const idProp = (route: RouteLocationNormalized) => ({ id: String(route.params.id) })

export const router = createRouter({
  // the Go server serves the app for every path outside /api/ and /assets/
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'index', component: IndexPage },
    { path: '/ar/', name: 'artists', component: () => import('@/pages/ArtistsPage.vue') },
    {
      path: '/ar/:id(\\d+)/',
      name: 'artist',
      component: () => import('@/pages/ArtistPage.vue'),
      props: idProp,
    },
    {
      path: '/al/:id(\\d+)/',
      name: 'album',
      component: () => import('@/pages/AlbumPage.vue'),
      props: idProp,
    },
    {
      path: '/s/:id(\\d+)/',
      name: 'song',
      component: () => import('@/pages/SongPage.vue'),
      props: idProp,
    },
    { path: '/pl/', name: 'playlists', component: () => import('@/pages/PlaylistsPage.vue') },
    {
      path: '/pl/:id(\\d+)/',
      name: 'playlist',
      component: () => import('@/pages/PlaylistPage.vue'),
      props: idProp,
    },
    { path: '/changes/', name: 'changes', component: () => import('@/pages/ChangesPage.vue') },
    { path: '/recent/', name: 'recent', component: () => import('@/pages/RecentPage.vue') },
    { path: '/search/', name: 'search', component: () => import('@/pages/SearchPage.vue') },
    { path: '/stats/', name: 'stats', component: () => import('@/pages/StatsPage.vue') },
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
