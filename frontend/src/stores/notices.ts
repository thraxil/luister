import { defineStore } from 'pinia'
import { ref } from 'vue'

export interface Notice {
  id: number
  message: string
}

/** Short-lived error messages shown at the top of the page. */
export const useNotices = defineStore('notices', () => {
  const notices = ref<Notice[]>([])
  let nextId = 0

  function dismiss(id: number) {
    notices.value = notices.value.filter((n) => n.id !== id)
  }

  function error(message: string, err?: unknown) {
    if (err) console.error(message, err)
    const id = ++nextId
    notices.value.push({ id, message })
    setTimeout(() => dismiss(id), 6000)
  }

  return { notices, error, dismiss }
})
