import { onUnmounted, ref } from 'vue'
import { api } from './api'
import { marks, me, markGuestCode, run, toast } from './store'

export function useRedemption() {
  const copied = ref('')
  let timer: number
  onUnmounted(() => clearTimeout(timer))
  async function copy(id: string, value: string, count = 1) {
    try {
      await navigator.clipboard.writeText(value)
      copied.value = id
      clearTimeout(timer)
      timer = window.setTimeout(() => (copied.value = ''), 2200)
      toast(count > 1 ? '已复制 ' + count + ' 个兑换码，每行一个' : '兑换码已复制')
    } catch {
      toast('浏览器无法自动复制，请长按或选中口令手动复制')
    }
  }
  function mark(id: string) {
    const done = !marks.value[id]
    const account = me.value
    if (!account?.id) {
      markGuestCode(id, done)
      return
    }
    run(async () => {
      await api('me/code-marks/' + encodeURIComponent(id), 'PUT', { done })
      account.codeMarks ??= {}
      account.codeMarks[id] = done
      toast(
        done ? '已标记为已兑换，停止这条提醒' : '已撤销兑换标记',
        done
          ? () => {
              if (me.value?.id === account.id && marks.value[id]) mark(id)
            }
          : undefined,
      )
    })
  }
  return { copy, mark, copied }
}
