import { onActivated, onDeactivated, onMounted, onUnmounted, ref } from 'vue'

// Keep card countdowns in sync without triggering the page's data refresh.
const tick = ref(Date.now())
let timer: number
let users = 0

function update() {
  tick.value = Date.now()
}

export function useSecondClock() {
  let active = false
  function start() {
    if (active) return
    active = true
    if (++users > 1) return
    update()
    timer = window.setInterval(update, 1000)
    document.addEventListener('visibilitychange', update)
  }
  function stop() {
    if (!active) return
    active = false
    if (--users) return
    clearInterval(timer)
    document.removeEventListener('visibilitychange', update)
  }
  onMounted(start)
  onActivated(start)
  onDeactivated(stop)
  onUnmounted(stop)
  return tick
}
