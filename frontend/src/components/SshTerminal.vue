<script setup lang="ts">
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import { onMounted, onUnmounted, ref, watch } from 'vue'

import { AckSSHTerminal, EventsOn, ResizeSSHTerminal, WriteSSHTerminal } from '@/api'
import { useSessionsStore } from '@/stores/sessions'
import '@xterm/xterm/css/xterm.css'

const props = defineProps<{
  profileId: string
  sessionId: string
  generation: number
  active: boolean
}>()

const host = ref<HTMLElement | null>(null)
let term: Terminal | null = null
let fit: FitAddon | null = null
let observer: ResizeObserver | undefined
let fitFrame = 0
let offOutput: (() => void) | null = null
let offClosed: (() => void) | null = null
const closed = ref(false)
const sessions=useSessionsStore()
const inputError=ref('')
let queued=0
let operations=Promise.resolve()
function enqueue(size:number,operation:()=>Promise<unknown>){
  if(queued+size>65536){inputError.value='Terminal input queue is full; this input was not sent.';return}
  queued+=size
  operations=operations.then(async()=>{if(term&&!closed.value)await operation()}).catch(()=>{inputError.value='Terminal operation failed; check the session before retrying.'}).finally(()=>{queued-=size})
}

const scrollback = 5000

type StreamEvent = { profileId: string; sessionId: string; generation: number }
function owns(e: StreamEvent) {
  return e?.profileId === props.profileId && e.sessionId === props.sessionId && e.generation === props.generation
}

function decodeBase64(b64: string): Uint8Array {
  const bin = atob(b64)
  const out = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

function bytesToBase64(bytes: Uint8Array): string {
  let bin = ''
  for (const b of bytes) bin += String.fromCharCode(b)
  return btoa(bin)
}

async function sendInput(data: string) {
  if (!props.active || closed.value) return
  const bytes=new TextEncoder().encode(data)
  enqueue(Math.max(32,bytes.length),()=>WriteSSHTerminal(props.profileId,props.sessionId,props.generation,bytesToBase64(bytes)))
}

async function fitTerminal() {
  const el = host.value
  if (!term || !fit || !el || !el.clientWidth || !el.clientHeight) return
  // A v-show tab has no measurable cells until it is visible. Keep receiving
  // output while hidden, but attach the renderer only on its first visible fit.
  if (!term.element) term.open(el)
  fit.fit()
  const cols = term.cols
  const rows = term.rows
  if (props.active) {
    enqueue(32,()=>ResizeSSHTerminal(props.profileId, props.sessionId, props.generation, cols, rows))
  }
}

function scheduleFit() {
  cancelAnimationFrame(fitFrame)
  fitFrame = requestAnimationFrame(() => void fitTerminal())
}

function confirmPaste(text: string): boolean {
  if (text.length > 4096) return window.confirm('Paste a large block of text into the remote shell?')
  if (text.includes('\n') || text.includes('\r')) {
    return window.confirm('Paste multiple lines into the remote shell?')
  }
  if (/[\x00-\x08\x0e-\x1f\x7f]/.test(text)) {
    return window.confirm('Paste text that includes control characters?')
  }
  return true
}

function mountTerminal() {
  if (!host.value || term) return
  closed.value = false
  term = new Terminal({
    cursorBlink: true,
    fontSize: 13,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
    scrollback,
    allowProposedApi: false,
    linkHandler: {
      activate(_event, uri) {
        if (/^https?:\/\//i.test(uri)) {
          window.open(uri, '_blank', 'noopener,noreferrer')
        }
      },
    },
  })
  fit = new FitAddon()
  term.parser.registerOscHandler(52, () => true)
  term.loadAddon(fit)
  observer = new ResizeObserver(scheduleFit)
  observer.observe(host.value)
  scheduleFit()

  term.onData((data) => void sendInput(data))

  term.attachCustomKeyEventHandler((event) => {
    if (event.type === 'keydown' && (event.metaKey || event.ctrlKey) && event.key === 'v') {
      void handlePaste()
      return false
    }
    return true
  })

  offOutput = watch(()=>sessions.pendingOutput[props.profileId], (payload) => {
    if (!payload || !owns(payload) || closed.value || !term) return
    term.write(decodeBase64(payload.data), () => {
      if(sessions.pendingOutput[props.profileId]===payload) delete sessions.pendingOutput[props.profileId]
      void AckSSHTerminal(payload.profileId, payload.sessionId, payload.generation, payload.sequence).catch(() => {})
    })
  },{immediate:true})

  offClosed = EventsOn('ssh:terminal_closed', (payload: StreamEvent) => {
    if (!owns(payload)) return
    closed.value = true
    term?.writeln('\r\n\r\n[session ended]')
  })
}

async function handlePaste() {
  try {
    const text = await navigator.clipboard.readText()
    if (!text || !confirmPaste(text)) return
    await sendInput(text)
  } catch {
    // Clipboard denied — user can type manually.
  }
}

onMounted(() => {
  mountTerminal()
})

onUnmounted(() => {
  observer?.disconnect()
  cancelAnimationFrame(fitFrame)
  offOutput?.()
  offClosed?.()
  term?.dispose()
  term = null
  fit = null
})

watch(
  () => props.active,
  (now) => {
    if (now) {
      closed.value = false
      scheduleFit()
    }
  },
)
</script>

<template>
  <section class="rounded-2xl border border-line bg-[#0d1117] p-2" aria-label="SSH terminal">
    <p class="px-2 pb-2 text-xs text-ink-muted">
      Remote output is untrusted. Clipboard requests from the server are blocked. Links open only when you activate them.
    </p>
    <div ref="host" class="ssh-terminal-host h-[min(70vh,520px)] w-full overflow-hidden rounded-lg" />
    <p v-if="inputError" role="alert">{{ inputError }}</p>
  </section>
</template>

<style scoped>
.ssh-terminal-host :deep(.xterm) {
  padding: 4px;
}
</style>