<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { X, Upload, RotateCcw, Check, Undo2 } from '@lucide/vue'
import { type ArtSlot } from '../api'
import { cover, logo } from '../store'
import { busy, error, stamp, updateArtwork, type Source } from './manage'

const props = defineProps<{ game: Source }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const slots: ArtSlot[] = ['cover', 'icon']
const title = { cover: '背景图', icon: '游戏图标' }
const pending = ref<Partial<Record<ArtSlot, { file: File; url: string }>>>({})
const message = ref('')
const loading = ref(false)
const changed = computed(() => slots.filter((slot) => pending.value[slot]))
onMounted(() => dialog.value?.showModal())
const inputs: Partial<Record<ArtSlot, HTMLInputElement>> = {}
function close() {
  if (!busy.value && !loading.value) dialog.value?.close()
}
async function choose(slot: ArtSlot, event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  message.value = ''
  if (file.size > 8 * 1024 * 1024) {
    message.value = '单张图片不能超过 8 MiB'
    return
  }
  if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type)) {
    message.value = '请使用 JPEG、PNG 或 WebP 图片'
    return
  }
  loading.value = true
  try {
    const url = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result))
      reader.onerror = reject
      reader.readAsDataURL(file)
    })
    const image = new Image()
    image.src = url
    await image.decode()
    if (
      image.naturalWidth * image.naturalHeight > 24000000 ||
      Math.max(image.naturalWidth, image.naturalHeight) > 12000
    ) {
      message.value = '图片尺寸过大，请使用最长边不超过 12000 像素、总计不超过 2400 万像素的图片。'
      return
    }
    pending.value[slot] = { file, url }
  } catch {
    message.value = '无法读取这张图片，请检查文件。'
  } finally {
    loading.value = false
  }
}
async function reset(slot: ArtSlot) {
  if (!confirm('删除自定义' + title[slot] + '并恢复自动更新？')) return
  message.value = ''
  if (!(await updateArtwork(props.game.id, [{ slot, file: null }]))) message.value = error.value
}
async function save() {
  const changes = changed.value.map((slot) => ({ slot, file: pending.value[slot]!.file }))
  if (!changes.length) return
  if (await updateArtwork(props.game.id, changes)) close()
  else message.value = error.value
}
</script>

<template>
  <dialog
    ref="dialog"
    aria-labelledby="art-title"
    class="art-editor"
    @close="emit('close')"
    @cancel="(busy || loading) && $event.preventDefault()"
  >
    <div class="dialog-body">
      <button class="quiet x" aria-label="关闭图片管理" @click="close" :disabled="busy || loading">
        <X />
      </button>
      <h2 id="art-title">管理游戏图片</h2>
      <p class="hint">
        来源为{{ game.art.provider
        }}{{
          game.art.release ? ' · ' + game.art.release : ''
        }}。上传后仅替换所选图片，其他图片仍会自动更新。
      </p>
      <div class="preview">
        <img class="backdrop" :src="pending.cover?.url || cover(game.id)" alt="背景预览" />
        <div class="identity">
          <img :src="pending.icon?.url || logo(game.id)" alt="图标预览" /><b>{{ game.name }}</b>
        </div>
      </div>
      <div v-for="slot in slots" :key="slot" class="art-row">
        <div class="art-caption">
          <b>{{ title[slot] }}</b>
          <span
            class="admin-tag"
            :class="pending[slot] ? 'queued' : game.art[slot].custom ? 'rules' : 'ai'"
            >{{
              pending[slot]
                ? '待保存'
                : game.art[slot].custom
                  ? '自定义'
                  : game.art[slot].url
                    ? '自动'
                    : '内置'
            }}</span
          >
          <small>{{
            pending[slot]?.file.name ||
            (game.art[slot].url
              ? game.art[slot].width +
                ' × ' +
                game.art[slot].height +
                ' · ' +
                stamp(game.art[slot].updated)
              : '暂用内置图片')
          }}</small>
        </div>
        <div class="art-actions">
          <input
            hidden
            type="file"
            :ref="
              (el) => {
                inputs[slot] = el as HTMLInputElement
              }
            "
            :aria-label="'选择' + title[slot]"
            accept="image/jpeg,image/png,image/webp"
            @change="choose(slot, $event)"
            :disabled="busy || loading"
          />
          <button
            class="outline"
            :disabled="busy || loading"
            :aria-label="'上传' + title[slot]"
            @click="inputs[slot]?.click()"
          >
            <Upload />上传
          </button>
          <button
            v-if="pending[slot]"
            class="admin-link"
            :disabled="busy || loading"
            @click="delete pending[slot]"
          >
            <Undo2 />撤销
          </button>
          <button
            v-else-if="game.art[slot].custom"
            class="admin-link"
            :aria-label="title[slot] + '恢复自动'"
            :disabled="busy || loading"
            @click="reset(slot)"
          >
            <RotateCcw />恢复自动
          </button>
        </div>
      </div>
      <p class="hint">支持 PNG、JPEG、静态 WebP，单张不超过 8 MiB。建议使用 16:9 横图和正方形图标。</p>
      <p v-if="message" class="error" role="alert">{{ message }}</p>
      <div class="footer-actions">
        <button class="outline" :disabled="busy || loading" @click="close">取消</button>
        <button class="primary" :disabled="busy || loading || !changed.length" @click="save">
          <Check />{{ busy ? '正在保存…' : '保存图片' }}
        </button>
      </div>
    </div>
  </dialog>
</template>

<style scoped>
.art-editor {
  width: min(500px, 94%);
  padding: 0;
}
.preview,
.backdrop {
  width: 100%;
  border-radius: 14px;
}
.preview {
  position: relative;
  overflow: hidden;
  background: var(--soft);
  margin: 16px 0 4px;
}
.backdrop {
  display: block;
  aspect-ratio: 2.35;
  object-fit: cover;
}
.identity {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: flex-end;
  gap: 12px;
  padding: 17px;
  color: white;
  font-size: 18px;
  background: linear-gradient(transparent 20%, #0e1424cd);
}
.identity img {
  width: 54px;
  height: 54px;
  border: 2px solid #ffffffc9;
  border-radius: 14px;
  object-fit: cover;
}
.art-row,
.footer-actions,
.art-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.art-row {
  padding: 14px 0;
  border-bottom: 1px solid var(--line);
}
.art-caption {
  flex: 1;
  min-width: 124px;
}
.art-caption b {
  margin-right: 8px;
}
.art-caption small {
  margin-top: 6px;
}
.art-actions input {
  display: none;
}
.art-actions .outline {
  min-height: 34px;
  padding: 0 11px;
}
.footer-actions {
  justify-content: flex-end;
  margin-top: 20px;
}
@media (max-width: 480px) {
  .dialog-body {
    padding: 19px;
  }
  .identity {
    padding: 12px;
    font-size: 16px;
  }
  .identity img {
    width: 42px;
    height: 42px;
  }
  .art-caption small {
    font-size: 11.5px;
  }
}
</style>
