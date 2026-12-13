import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import { router } from './router'
import { api } from './api/client'
import { Playback, playbackKey } from './player/playback'
import { useNotices } from './stores/notices'
import { usePlayerStore } from './stores/player'
import './styles.css'

const app = createApp(App)
const pinia = createPinia()
app.use(pinia)
app.use(router)

// one audio element and controller for the life of the page, outside any
// component, so navigating never interrupts playback
const playback = new Playback(usePlayerStore(pinia), new Audio(), api, useNotices(pinia))
playback.start()
app.provide(playbackKey, playback)

app.mount('#app')
