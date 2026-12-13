import { defineStore } from 'pinia'
import { ref } from 'vue'

export interface Notice {
  id: number
  kind: 'error' | 'info'
  message: string
}

/** Short-lived messages shown at the top of the page. */
export const useNotices = defineStore('notices', () => {
  const notices = ref<Notice[]>([])
  let nextId = 0

  function dismiss(id: number) {
    notices.value = notices.value.filter((n) => n.id !== id)
  }

  function add(kind: Notice['kind'], message: string) {
    const id = ++nextId
    notices.value.push({ id, kind, message })
    setTimeout(() => dismiss(id), 6000)
  }

  function error(message: string, err?: unknown) {
    if (err) console.error(message, err)
    add('error', message)
  }

  function info(message: string) {
    add('info', message)
  }

  return { notices, error, info, dismiss }
})
