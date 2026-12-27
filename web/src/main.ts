import { createApp } from 'vue'
import { bundledLogo, bundledCover, bundledPlaceholder } from './store'
import './style.css'
import './responsive.css'

// Capture failed local artwork once for the library, subscription and admin views.
document.addEventListener(
  'error',
  (event) => {
    const img = event.target
    if (!(img instanceof HTMLImageElement)) return
    const cached = img
      .getAttribute('src')
      ?.match(/^\/api\/v1\/games\/([a-z0-9_-]+)\/art\/(icon|cover)\?/)
    if (cached) {
      img.src = cached[2] === 'icon' ? bundledLogo(cached[1]) : bundledCover(cached[1])
      return
    }
    const match = img
      .getAttribute('src')
      ?.match(/^\/art\/([a-z0-9_-]+)\/(icon|cover)\.(?:png|jpg|webp)$/)
    if (match) img.src = bundledPlaceholder(match[1], match[2])
  },
  true,
)

const page = /^\/admin(?:\/|$)/.test(location.pathname) ? import('./Admin.vue') : import('./App.vue')
page.then((module) => createApp(module.default).mount('#app'))
