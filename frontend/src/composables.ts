import { ref, shallowRef, watch, watchEffect, type Ref, type WatchSource } from 'vue'

/**
 * Loads data for a page, reloading when source changes. Responses to
 * superseded loads are dropped.
 */
export function useLoader<T>(load: () => Promise<T>, source?: WatchSource) {
  const data = shallowRef<T | null>(null)
  const error = shallowRef<unknown>(null)
  const loading = ref(true)
  let seq = 0

  async function run() {
    const mine = ++seq
    loading.value = true
    error.value = null
    try {
      const result = await load()
      if (mine === seq) data.value = result
    } catch (err) {
      if (mine === seq) error.value = err
    } finally {
      if (mine === seq) loading.value = false
    }
  }

  if (source) watch(source, run, { immediate: true })
  else void run()
  return { data, error, loading, reload: run }
}

export function useTitle(title: Ref<string | null | undefined> | (() => string | null | undefined)) {
  watchEffect(() => {
    const t = typeof title === 'function' ? title() : title.value
    document.title = t ? `${t} | Luister` : 'Luister'
  })
}
