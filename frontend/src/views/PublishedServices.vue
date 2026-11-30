<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { RouterLink } from 'vue-router'

import logo from '@/assets/images/app-logo.png'
import ContextMenu from '@/components/ContextMenu.vue'
import DeletePublishedServiceDialog from '@/components/DeletePublishedServiceDialog.vue'
import PublishedServiceDetail from '@/components/PublishedServiceDetail.vue'
import PublishedServiceForm from '@/components/PublishedServiceForm.vue'
import PublishedServiceWizard from '@/components/PublishedServiceWizard.vue'
import PublicationConsentDialog from '@/components/PublicationConsentDialog.vue'
import type { ContextMenuItem } from '@/lib/menu'
import {
  primaryActionLabel,
  publishedPresentation,
  publishedToneClasses,
} from '@/lib/publishedStatus'
import { OpenPublishedServiceURL } from '@/api'
import { usePublishedStore } from '@/stores/published'
import type { main } from '@/lib/bindings'

const store = usePublishedStore()

const showAdd = ref(false)
const editTarget = ref<main.PublishedServiceView | null>(null)
const formError = ref('')
const formSaving = ref(false)
const formSavingHint = ref('')

const detailId = ref<string | null>(null)
const actionError = ref('')
const busy = ref('')
const verifyingId = ref('')
const copiedId = ref('')

const consentTarget = ref<main.PublishedServiceView | null>(null)
const deleteTarget = ref<main.PublishedServiceView | null>(null)
const verifyDetail = ref('')

const menu = ref<{ x: number; y: number; service: main.PublishedServiceView } | null>(null)

const cloudflaredLabel = computed(() => {
  const c = store.cloudflared
  if (!c?.installed) return 'cloudflared not found on PATH'
  if (!c.supported) return c.message || `cloudflared ${c.version ?? ''} is too old (need 2025.4.0+)`
  return `cloudflared ${c.version}`
})

const selected = computed(() => store.services.find((s) => s.id === detailId.value) ?? null)
const selectedRuntime = computed(() => (detailId.value ? store.runtimes[detailId.value] ?? null : null))

function statusFor(svc: main.PublishedServiceView) {
  return publishedPresentation(svc, store.runtimes[svc.id])
}

function openDetail(id: string) {
  detailId.value = id
  verifyDetail.value = ''
  void store.detail(id)
}

function closeDetail() {
  detailId.value = null
  verifyDetail.value = ''
}

function isRunning(id: string) {
  const p = store.runtimes[id]?.process
  return p === 'running' || p === 'starting'
}

async function saveForm(input: main.PublishedServiceInputView) {
  formSaving.value = true
  const stopping = !!editTarget.value && isRunning(editTarget.value.id)
  formSavingHint.value = input.fetchTunnelToken
    ? 'Fetching Cloudflare connector token via cloudflared — often 5–30s, up to 90s if login or network is slow.'
    : stopping
      ? 'Stopping the connector and saving…'
      : ''
  formError.value = ''
  try {
    if (editTarget.value) {
      await store.update(editTarget.value.id, input)
      editTarget.value = null
    } else {
      const created = await store.create(input)
      showAdd.value = false
      openDetail(created.id)
    }
  } catch (e) {
    formError.value = e instanceof Error ? e.message : String(e)
  } finally {
    formSaving.value = false
    formSavingHint.value = ''
  }
}

async function runStart(svc: main.PublishedServiceView) {
  if (!svc.consentCurrent) {
    consentTarget.value = svc
    return
  }
  if (busy.value) return
  busy.value = svc.id
  actionError.value = ''
  try {
    await store.start(svc.id)
    if (detailId.value === svc.id) await store.detail(svc.id)
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : String(e)
  } finally {
    busy.value = ''
  }
}

async function afterConsent() {
  const svc = consentTarget.value
  consentTarget.value = null
  if (!svc) return
  try {
    await store.consent(svc.id)
    const fresh = store.services.find((s) => s.id === svc.id) ?? svc
    await runStart(fresh)
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : String(e)
  }
}

async function runStop(id: string) {
  if (busy.value) return
  busy.value = id
  actionError.value = ''
  try {
    await store.stop(id)
    if (detailId.value === id) await store.detail(id)
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : String(e)
  } finally {
    busy.value = ''
  }
}

async function runRestart(id: string) {
  if (busy.value) return
  busy.value = id
  actionError.value = ''
  try {
    await store.restart(id)
    if (detailId.value === id) await store.detail(id)
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : String(e)
  } finally {
    busy.value = ''
  }
}

async function confirmDelete() {
  const svc = deleteTarget.value
  if (!svc) return
  deleteTarget.value = null
  try {
    const rt = store.runtimes[svc.id]
    if (rt?.process === 'running' || rt?.process === 'starting') {
      await store.stop(svc.id)
    }
    if (detailId.value === svc.id) closeDetail()
    await store.remove(svc.id)
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : String(e)
  }
}

async function copyPublic(svc: main.PublishedServiceView) {
  const url = svc.publicUrl || `https://${svc.publicHostname}${svc.publicPath || ''}`
  await navigator.clipboard.writeText(url)
  copiedId.value = svc.id
  window.setTimeout(() => {
    if (copiedId.value === svc.id) copiedId.value = ''
  }, 1500)
}

async function openPublic(svc: main.PublishedServiceView) {
  actionError.value = ''
  try {
    await OpenPublishedServiceURL(svc.id)
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : String(e)
  }
}

async function runVerifyPublic(id: string) {
  if (verifyingId.value) return
  verifyingId.value = id
  verifyDetail.value = ''
  try {
    const res = await store.verifyPublic(id)
    verifyDetail.value = res?.detail || String(res?.state ?? 'unknown')
    if (detailId.value === id) await store.detail(id)
  } catch (e) {
    verifyDetail.value = e instanceof Error ? e.message : String(e)
  } finally {
    verifyingId.value = ''
  }
}

function runPrimary(svc: main.PublishedServiceView) {
  const status = statusFor(svc)
  switch (status.primary) {
    case 'start':
    case 'retry':
      return void runStart(svc)
    case 'stop':
      return void runStop(svc.id)
    case 'configure_tunnel':
      editTarget.value = svc
      return
    case 'consent':
      consentTarget.value = svc
      return
    case 'check_local':
      openDetail(svc.id)
      actionError.value = `Start or check ${svc.originUrl} on this machine, then Retry.`
      return
    case 'verify_public':
      return void runVerifyPublic(svc.id)
    default:
      return
  }
}

function openMenu(event: MouseEvent, svc: main.PublishedServiceView) {
  event.preventDefault()
  event.stopPropagation()
  menu.value = { x: event.clientX, y: event.clientY, service: svc }
}

function menuItems(svc: main.PublishedServiceView): ContextMenuItem[] {
  const running =
    store.runtimes[svc.id]?.process === 'running' || store.runtimes[svc.id]?.process === 'starting'
  return [
    { id: 'restart', label: 'Restart', disabled: busy.value === svc.id },
    { id: 'edit', label: 'Edit service' },
    { id: 'diagnostics', label: 'View diagnostics' },
    { id: 'copy', label: 'Copy public URL' },
    { id: 'open', label: 'Open public endpoint' },
    { id: 'delete', label: 'Delete service', danger: true, divider: true, disabled: running && busy.value === svc.id },
  ]
}

function onMenuSelect(id: string) {
  const svc = menu.value?.service
  menu.value = null
  if (!svc) return
  if (id === 'restart') void runRestart(svc.id)
  if (id === 'edit') editTarget.value = svc
  if (id === 'diagnostics') openDetail(svc.id)
  if (id === 'copy') void copyPublic(svc)
  if (id === 'open') openPublic(svc)
  if (id === 'delete') deleteTarget.value = svc
}

onMounted(async () => {
  store.init()
  await store.refresh()
  store.startPolling()
})

onUnmounted(() => store.stopPolling())
</script>

<template>
  <div class="mx-auto flex w-full max-w-6xl flex-col gap-5">
    <header class="flex flex-wrap items-start justify-between gap-4">
      <RouterLink :to="{ name: 'dashboard' }" class="no-drag flex min-w-0 items-center gap-4 rounded-xl transition hover:opacity-90">
        <img :src="logo" alt="" class="h-16 w-16 shrink-0 object-contain sm:h-20 sm:w-20" />
        <div>
          <p class="text-[10px] font-semibold uppercase tracking-[0.2em] text-brand">Published Services</p>
          <h1 class="text-2xl font-semibold text-ink">Publish local services through secure tunnels</h1>
          <p class="mt-1 text-sm text-ink-muted">Manage applications Tobiro exposes — not raw cloudflared admin.</p>
          <p class="mt-1 text-xs" :class="store.cloudflared?.supported ? 'text-ok' : 'text-warn'">{{ cloudflaredLabel }}</p>
        </div>
      </RouterLink>
      <div class="flex flex-wrap items-center gap-2">
        <RouterLink :to="{ name: 'dashboard' }" class="btn-ghost no-drag">← Connections</RouterLink>
        <button
          type="button"
          class="no-drag inline-flex h-9 items-center rounded-lg bg-brand px-4 text-sm font-semibold text-surface-1 hover:bg-brand-strong"
          @click="showAdd = true"
        >
          Add service
        </button>
      </div>
    </header>

    <section
      v-if="store.services.length > 0"
      class="grid grid-cols-2 gap-2 sm:grid-cols-4"
      aria-label="Published services summary"
    >
      <div class="rounded-xl border border-line bg-surface-1 px-3 py-2">
        <p class="text-[10px] uppercase tracking-wide text-ink-faint">Total</p>
        <p class="text-lg font-semibold text-ink">{{ store.summary.total }}</p>
      </div>
      <div class="rounded-xl border border-line bg-surface-1 px-3 py-2">
        <p class="text-[10px] uppercase tracking-wide text-ink-faint">Verified reachable</p>
        <p class="text-lg font-semibold text-ok">{{ store.summary.reachable }}</p>
      </div>
      <div class="rounded-xl border border-line bg-surface-1 px-3 py-2">
        <p class="text-[10px] uppercase tracking-wide text-ink-faint">Needs attention</p>
        <p class="text-lg font-semibold text-warn">{{ store.summary.needsAttention }}</p>
      </div>
      <div class="rounded-xl border border-line bg-surface-1 px-3 py-2">
        <p class="text-[10px] uppercase tracking-wide text-ink-faint">Stopped</p>
        <p class="text-lg font-semibold text-ink-muted">{{ store.summary.stopped }}</p>
      </div>
    </section>

    <p v-if="store.error" class="rounded-lg border border-bad/30 bg-bad/10 px-3 py-2 text-sm text-bad">{{ store.error }}</p>
    <p v-if="actionError" class="rounded-lg border border-bad/30 bg-bad/10 px-3 py-2 text-sm text-bad">{{ actionError }}</p>

    <button
      v-if="store.services.length === 0 && !store.loading"
      type="button"
      class="no-drag w-full rounded-2xl border border-dashed border-line-strong bg-surface-1 px-6 py-14 text-center transition hover:border-brand"
      @click="showAdd = true"
    >
      <h2 class="text-lg font-semibold text-ink">Publish your first local service</h2>
      <p class="mx-auto mt-2 max-w-lg text-sm text-ink-muted">
        Walk through service, tunnel, and public URL. Tobiro runs the connector locally; DNS and ingress stay in your Cloudflare account.
      </p>
    </button>

    <div v-else class="grid min-h-0 gap-4 lg:grid-cols-[minmax(0,1.2fr)_minmax(280px,0.9fr)]">
      <div class="space-y-2">
        <article
          v-for="svc in store.services"
          :key="svc.id"
          class="rounded-xl border bg-surface-1 px-3 py-2.5 transition"
          :class="detailId === svc.id ? 'border-brand ring-1 ring-brand/40' : 'border-line hover:border-line-strong'"
        >
          <div class="flex items-start gap-3">
            <button type="button" class="mt-0.5 grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-brand/15 text-sm font-bold text-brand" @click="openDetail(svc.id)">
              {{ svc.name.slice(0, 1).toUpperCase() }}
            </button>
            <button type="button" class="min-w-0 flex-1 text-left" @click="openDetail(svc.id)">
              <div class="flex flex-wrap items-center gap-2">
                <h2 class="truncate text-sm font-semibold text-ink">{{ svc.name }}</h2>
                <span
                  class="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[10px] font-medium"
                  :class="publishedToneClasses(statusFor(svc).tone).chip"
                >
                  <span
                    class="h-1.5 w-1.5 rounded-full"
                    :class="[publishedToneClasses(statusFor(svc).tone).dot, statusFor(svc).busy ? 'animate-pulse' : '']"
                  />
                  {{ statusFor(svc).label }}
                </span>
              </div>
              <p class="mt-0.5 truncate font-mono text-[11px] text-brand">{{ svc.publicUrl || svc.publicHostname }}</p>
              <p class="mt-0.5 truncate text-[11px] text-ink-faint">
                {{ svc.originUrl }} · Cloudflare Named Tunnel
              </p>
            </button>
            <div class="flex shrink-0 flex-col items-end gap-1 sm:flex-row sm:items-center">
              <button
                v-if="statusFor(svc).primary !== 'none'"
                type="button"
                class="btn-brand text-xs"
                :disabled="busy === svc.id || (statusFor(svc).primary === 'start' && !store.cloudflared?.supported)"
                @click.stop="runPrimary(svc)"
              >
                {{ busy === svc.id ? 'Working…' : primaryActionLabel(statusFor(svc).primary) }}
              </button>
              <button type="button" class="btn-ghost text-xs" @click.stop="copyPublic(svc)">
                {{ copiedId === svc.id ? 'Copied' : 'Copy URL' }}
              </button>
              <button type="button" class="btn-ghost px-2 text-xs" aria-label="More actions" @click="openMenu($event, svc)">
                ⋯
              </button>
            </div>
          </div>
          <p class="mt-1 pl-12 text-[11px] text-ink-muted">{{ statusFor(svc).hint }}</p>
        </article>
      </div>

      <PublishedServiceDetail
        v-if="selected"
        :service="selected"
        :runtime="selectedRuntime"
        :busy="busy === selected.id"
        :verifying="verifyingId === selected.id"
        :copied="copiedId === selected.id"
        :verify-detail="verifyDetail"
        @close="closeDetail"
        @primary="runPrimary(selected)"
        @start="runStart(selected)"
        @stop="runStop(selected.id)"
        @restart="runRestart(selected.id)"
        @edit="editTarget = selected"
        @verify="runVerifyPublic(selected.id)"
        @copy="copyPublic(selected)"
        @open="openPublic(selected)"
        @delete="deleteTarget = selected"
      />
      <div
        v-else
        class="hidden rounded-2xl border border-dashed border-line bg-surface-1/50 p-6 text-sm text-ink-muted lg:block"
      >
        Select a service to see the connection path, configuration, and diagnostics.
      </div>
    </div>

    <PublishedServiceWizard
      v-if="showAdd"
      :saving="formSaving"
      :saving-hint="formSavingHint"
      :error="formError"
      @close="showAdd = false; formError = ''"
      @save="saveForm"
    />

    <PublishedServiceForm
      v-if="editTarget"
      :key="editTarget.id"
      :service="editTarget"
      :running="isRunning(editTarget.id)"
      :saving="formSaving"
      :saving-hint="formSavingHint"
      :error="formError"
      @close="editTarget = null; formError = ''"
      @save="saveForm"
    />

    <PublicationConsentDialog
      v-if="consentTarget"
      :name="consentTarget.name"
      @close="consentTarget = null"
      @confirm="afterConsent"
    />

    <DeletePublishedServiceDialog
      v-if="deleteTarget"
      :name="deleteTarget.name"
      :running="
        !!deleteTarget &&
        (store.runtimes[deleteTarget.id]?.process === 'running' ||
          store.runtimes[deleteTarget.id]?.process === 'starting')
      "
      @close="deleteTarget = null"
      @confirm="confirmDelete"
    />

    <ContextMenu
      v-if="menu"
      :x="menu.x"
      :y="menu.y"
      :items="menuItems(menu.service)"
      @close="menu = null"
      @select="onMenuSelect"
    />
  </div>
</template>
