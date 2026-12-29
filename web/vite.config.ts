import { readdirSync } from 'node:fs'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
// Optional locally supplied artwork takes precedence over the SVG fallback.
const localArt: Record<string, string> = {}
for (const file of readdirSync(new URL('./public/art/', import.meta.url), { recursive: true })) {
  const path = file.toString().replaceAll('\\', '/')
  const match = /^([a-z0-9_-]+\/(?:icon|cover))\.(?:png|jpg|webp)$/.exec(path)
  if (match) localArt[match[1]] = '/art/' + path
}
export default defineConfig({
  define: { 'import.meta.env.GENTIAN_BUNDLED_ART': JSON.stringify(localArt) },
  plugins: [vue()],
  server: {
    proxy: Object.fromEntries(
      [
        '/api',
        '/cal/',
        '/mcp',
        '/.well-known/oauth-',
        '/oauth/register',
        '/oauth/token',
        '/oauth/revoke',
      ].map((prefix) => [prefix, 'http://127.0.0.1:8080']),
    ),
  },
})
