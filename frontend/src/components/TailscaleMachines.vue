<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

import type { domain } from '@/lib/bindings'

const props = defineProps<{
  devices: domain.TailscaleDevice[]
  connected: boolean
  loaded: boolean
  detail: string
}>()

const query = ref('')
const copied = ref('')
let copiedTimer: number | undefined

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.devices
  return props.devices.filter((d) =>
    [d.name, d.dnsName, d.ownerLogin, d.os, d.version, d.ip, d.ipv6, ...(d.tags ?? []), ...(d.subnets ?? [])]
      .some((value) => value?.toLowerCase().includes(q)),
  )
})

const countLabel = computed(() => {
  const n = filtered.value.length
  const total = props.devices.length
  const noun = total === 1 ? 'machine' : 'machines'
  return n === total ? `${total} ${noun}` : `${n} of ${total} ${noun}`
})

function lastSeenLabel(d: domain.TailscaleDevice): string {
  if (d.online) return 'Connected'
  if (!d.lastSeen) return 'Offline'
  const at = new Date(d.lastSeen)
  if (Number.isNaN(at.getTime())) return 'Offline'
  const now = new Date()
  const sameDay = at.toDateString() === now.toDateString()
  if (sameDay) return at.toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' })
  const opts: Intl.DateTimeFormatOptions = { month: 'short', day: 'numeric' }
  if (at.getFullYear() !== now.getFullYear()) opts.year = 'numeric'
  return at.toLocaleDateString('en-US', opts)
}

function lastSeenTitle(d: domain.TailscaleDevice): string {
  if (d.lastSeen) return new Date(d.lastSeen).toLocaleString()
  return d.status && d.status !== '-' ? d.status : ''
}

async function copy(text: string, key: string) {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    copied.value = key
    if (copiedTimer !== undefined) window.clearTimeout(copiedTimer)
    copiedTimer = window.setTimeout(() => (copied.value = ''), 1500)
  } catch {
    // Clipboard can be refused; the value stays visible in the row.
  }
}

type AddressPopover = { device: domain.TailscaleDevice; left: number; top: number; above: boolean }

const addr = ref<AddressPopover | null>(null)

function addressRows(d: domain.TailscaleDevice): string[] {
  return [d.name, d.dnsName, d.ipv6, d.ip].filter((value, i, all) => value && all.indexOf(value) === i)
}

function openAddresses(event: MouseEvent, device: domain.TailscaleDevice) {
  if (addr.value?.device === device) {
    addr.value = null
    return
  }
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  const width = 320
  const height = addressRows(device).length * 46 + 8
  const above = rect.top - height - 8 > 0 && rect.bottom + height + 8 > window.innerHeight
  const left = Math.max(8, Math.min(rect.left + rect.width / 2 - width / 2, window.innerWidth - width - 8))
  addr.value = { device, left, top: above ? rect.top - 8 : rect.bottom + 8, above }
}

function closeAddresses() {
  addr.value = null
}

function onWindowKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') closeAddresses()
}

onMounted(() => window.addEventListener('keydown', onWindowKeydown))
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onWindowKeydown)
  if (copiedTimer !== undefined) window.clearTimeout(copiedTimer)
})
</script>

<template>
  <section class="rounded-2xl border border-line bg-surface-1" aria-labelledby="ts-machines-heading">
    <header class="flex flex-wrap items-end justify-between gap-3 px-6 pt-5 pb-4">
      <div>
        <h2 id="ts-machines-heading" class="text-base font-semibold text-ink">Machines</h2>
        <p class="mt-0.5 text-xs text-ink-muted">Devices connected to this tailnet.</p>
      </div>
      <label v-if="connected && devices.length" class="relative w-full max-w-72">
        <svg
          class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-ink-faint"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          aria-hidden="true"
        >
          <circle cx="11" cy="11" r="7" />
          <path stroke-linecap="round" d="m20 20-3.5-3.5" />
        </svg>
        <input
          v-model="query"
          type="search"
          spellcheck="false"
          placeholder="Search by name, owner, tag, OS…"
          aria-label="Search machines"
          class="no-drag w-full rounded-lg border border-line bg-surface-0 py-1.5 pr-3 pl-9 text-sm text-ink outline-none transition placeholder:text-ink-faint focus:border-brand/60"
        />
      </label>
    </header>

    <p v-if="!connected" class="border-t border-line px-6 py-8 text-center text-sm text-ink-muted">
      Connect to see machines on this tailnet.
    </p>
    <p v-else-if="!loaded" class="border-t border-line px-6 py-8 text-center text-sm text-ink-muted">Loading…</p>
    <p v-else-if="!devices.length" class="border-t border-line px-6 py-8 text-center text-sm text-ink-muted">
      {{ detail || 'No machines reported.' }}
    </p>

    <template v-else>
      <p class="border-t border-line px-6 py-2.5 text-xs font-medium text-ink-muted">{{ countLabel }}</p>
      <div role="table" aria-label="Machines" class="border-t border-line">
        <div
          role="row"
          class="ts-grid border-b border-line px-6 py-2 text-[11px] font-semibold uppercase tracking-wide text-ink-faint"
        >
          <span role="columnheader">Machine</span>
          <span role="columnheader">Addresses</span>
          <span role="columnheader">Version</span>
          <span role="columnheader">Last seen</span>
        </div>

        <div
          v-for="device in filtered"
          :key="`${device.ip}-${device.name}`"
          role="row"
          class="ts-grid group items-start border-b border-line px-6 py-3.5 last:border-b-0 transition hover:bg-surface-2/60"
        >
          <div role="cell" class="min-w-0">
            <p class="flex min-w-0 items-center gap-2">
              <span class="truncate font-semibold text-ink" :title="device.dnsName || device.name">{{ device.name }}</span>
              <span
                v-if="device.self"
                class="shrink-0 rounded-md bg-brand/12 px-1.5 py-0.5 text-[10px] font-semibold text-brand"
              >This machine</span>
            </p>
            <p v-if="device.ownerLogin" class="mt-0.5 truncate text-xs text-ink-muted">{{ device.ownerLogin }}</p>
            <div
              v-if="device.subnets?.length || device.exitNode || device.tags?.length"
              class="mt-1.5 flex flex-wrap gap-1"
            >
              <span
                v-if="device.subnets?.length"
                class="ts-badge"
                :title="device.subnets.join(', ')"
              >Subnets</span>
              <span v-if="device.exitNode" class="ts-badge">Exit Node</span>
              <span v-for="tag in device.tags" :key="tag" class="ts-badge">{{ tag }}</span>
            </div>
          </div>

          <div role="cell" class="min-w-0">
            <button
              type="button"
              class="no-drag -mx-1.5 inline-flex max-w-full items-center gap-1 rounded-md px-1.5 py-0.5 text-[13px] text-ink transition hover:bg-ink/5"
              :class="{ 'bg-ink/5': addr?.device === device }"
              :aria-expanded="addr?.device === device"
              aria-haspopup="true"
              @click="openAddresses($event, device)"
            >
              <span class="truncate">{{ device.ip || '—' }}</span>
              <svg
                class="h-3.5 w-3.5 shrink-0 text-ink-muted transition-transform"
                :class="{ 'rotate-180': addr?.device === device }"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
                aria-hidden="true"
              >
                <path stroke-linecap="round" stroke-linejoin="round" d="m6 9 6 6 6-6" />
              </svg>
            </button>
          </div>

          <div role="cell" class="min-w-0 text-[13px]">
            <p v-if="device.version" class="truncate text-ink">{{ device.version }}</p>
            <p class="truncate" :class="device.version ? 'text-xs text-ink-muted' : 'text-ink'">{{ device.os || '—' }}</p>
          </div>

          <div role="cell" class="min-w-0 text-[13px]" :title="lastSeenTitle(device)">
            <span class="inline-flex items-center gap-1.5" :class="device.online ? 'text-ink' : 'text-ink-muted'">
              <span
                class="h-2 w-2 shrink-0 rounded-full"
                :class="device.online ? 'bg-ok' : 'bg-ink-faint/60'"
                aria-hidden="true"
              />
              {{ lastSeenLabel(device) }}
            </span>
          </div>
        </div>

        <p v-if="!filtered.length" class="px-6 py-6 text-center text-sm text-ink-muted">No machines match “{{ query }}”.</p>
      </div>
    </template>

    <Teleport to="body">
      <div v-if="addr" class="fixed inset-0 z-50" @pointerdown="closeAddresses" @wheel="closeAddresses">
        <div
          role="dialog"
          :aria-label="`Addresses for ${addr.device.name}`"
          class="absolute w-80 overflow-hidden rounded-xl border border-line bg-surface-1 shadow-2xl shadow-black/50"
          :style="{ left: `${addr.left}px`, top: `${addr.top}px`, transform: addr.above ? 'translateY(-100%)' : undefined }"
          @pointerdown.stop
        >
          <ul class="divide-y divide-line">
            <li v-for="value in addressRows(addr.device)" :key="value">
              <button
                type="button"
                class="no-drag flex w-full items-center gap-3 px-4 py-2.5 text-left text-[15px] text-ink transition hover:bg-ink/5 focus-visible:bg-ink/5 focus-visible:outline-none"
                :title="`Copy ${value}`"
                @click="copy(value, `${addr.device.name}:${value}`)"
              >
                <span class="min-w-0 flex-1 truncate">{{ value }}</span>
                <span v-if="copied === `${addr.device.name}:${value}`" class="shrink-0 text-xs font-medium text-ok">Copied</span>
                <svg
                  v-else
                  class="h-4.5 w-4.5 shrink-0 text-ink-muted"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.8"
                  aria-hidden="true"
                >
                  <rect x="8" y="8" width="12" height="12" rx="2.5" />
                  <path stroke-linecap="round" d="M16 8V6.5A2.5 2.5 0 0 0 13.5 4h-7A2.5 2.5 0 0 0 4 6.5v7A2.5 2.5 0 0 0 6.5 16H8" />
                </svg>
              </button>
            </li>
          </ul>
        </div>
      </div>
    </Teleport>
  </section>
</template>

<style scoped>
@reference '../style.css';
.ts-grid {
  display: grid;
  grid-template-columns: minmax(0, 2.2fr) minmax(0, 1.2fr) minmax(0, 1.2fr) minmax(0, 1fr);
  column-gap: 1rem;
}
.ts-badge {
  @apply rounded-md bg-surface-3 px-1.5 py-0.5 text-[11px] font-medium text-ink-muted;
}
</style>
