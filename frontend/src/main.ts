import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import { router } from './router'
import { api } from './api/client'
import { Playback, playbackKey } from './player/playback'
import { reloadOnStaleBuild } from './staleBuild'
import { useNotices } from './stores/notices'
import { usePlayerStore } from './stores/player'
import './styles.css'

const app = createApp(App)
const pinia = createPinia()
app.use(pinia)
app.use(router)

const player = usePlayerStore(pinia)
const notices = useNotices(pinia)

// two audio elements (one playing, one preloading the next song) and one
// controller for the life of the page, outside any component, so navigating
// never interrupts playback
const playback = new Playback(player, [new Audio(), new Audio()], api, notices)
playback.start()
app.provide(playbackKey, playback)

// after a deploy, pages this one hasn't loaded yet are gone
reloadOnStaleBuild(router, {
  playing: () => player.playing,
  notify: (message) => notices.error(message),
  load: (url) => window.location.assign(url),
})

app.mount('#app')
