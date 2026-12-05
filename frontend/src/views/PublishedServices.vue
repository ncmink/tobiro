<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import BackButton from '@/components/BackButton.vue'
import ContextMenu from '@/components/ContextMenu.vue'
import DeletePublishedServiceDialog from '@/components/DeletePublishedServiceDialog.vue'
import PublishedServiceDetail from '@/components/PublishedServiceDetail.vue'
import PublishedServiceForm from '@/components/PublishedServiceForm.vue'
import PublishedServiceWizard from '@/components/PublishedServiceWizard.vue'
import PublicationConsentDialog from '@/components/PublicationConsentDialog.vue'
import type { ContextMenuItem } from '@/lib/menu'
import {
  primaryActionLabel,
  publishedLink,
  publishedPresentation,
  publishedToneClasses,
} from '@/lib/publishedStatus'
import { errorMessage } from '@/lib/state'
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
type DetailTab = 'overview' | 'config' | 'diagnostics'
const detailTab = ref<DetailTab>('overview')
const actionError = ref('')
const busy = ref('')
const verifyingId = ref('')
const copiedId = ref('')

const consentTarget = ref<main.PublishedServiceView | null>(null)
const deleteTarget = ref<main.PublishedServiceView | null>(null)
const verifyResult = ref<{ id: string; url: string; detail: string } | null>(null)

const menu = ref<{ x: number; y: number; service: main.PublishedServiceView; trigger: HTMLElement } | null>(null)

const selected = computed(() => store.services.find((s) => s.id === detailId.value) ?? null)
const selectedRuntime = computed(() => (detailId.value ? store.runtimes[detailId.value] ?? null : null))
const selectedCheck = computed(() => {
  const svc = selected.value
  const result = verifyResult.value
  return svc && result?.id === svc.id && result.url === publishedLink(svc, selectedRuntime.value) ? result.detail : ''
})

const rows = computed(() => store.services.map((service) => {
  const runtime = store.runtimes[service.id]
  const status = publishedPresentation(service, runtime)
  return {
    service,
    status,
    tone: publishedToneClasses(status.tone),
    link: publishedLink(service, runtime),
    active: isRunning(service.id),
  }
}))

const providerGroups = computed(() =>
  [
    {
      key: 'ngrok',
      label: 'ngrok',
      hint: 'Public links from your ngrok account',
      mark: 'bg-info/15 text-info',
      rows: rows.value.filter((r) => r.service.provider === 'ngrok'),
    },
    {
      key: 'cloudflare',
      label: 'Cloudflare Tunnel',
      hint: 'Your own domain through a Cloudflare Named Tunnel',
      mark: 'bg-[#f38020]/15 text-[#f38020]',
      rows: rows.value.filter((r) => r.service.provider !== 'ngrok'),
    },
  ].filter((g) => g.rows.length),
)

const counts = computed(() => {
  const out = { ok: 0, attention: 0, stopped: 0 }
  for (const { status } of rows.value) {
    if (status.id === 'reachable') out.ok += 1
    else if (status.id === 'stopped') out.stopped += 1
    else if (status.tone === 'warn' || status.tone === 'bad') out.attention += 1
  }
  return out
})

function openDetail(id: string, tab: DetailTab = 'overview') {
  detailId.value = id
  detailTab.value = tab
  void store.detail(id).catch((err) => {
    if (detailId.value === id) actionError.value = errorMessage(err, 'Could not load service details.')
  })
}

function closeDetail() {
  const id = detailId.value
  detailId.value = null
  if (id) void nextTick(() => document.getElementById(`publication-row-${id}`)?.focus())
}

function openEdit(svc: main.PublishedServiceView) {
  formError.value = ''
  editTarget.value = svc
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
      if (verifyResult.value?.id === editTarget.value.id) verifyResult.value = null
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
  if (verifyResult.value?.id === svc.id) verifyResult.value = null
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
    await store.consent(svc.id, svc.provider)
    const fresh = store.services.find((s) => s.id === svc.id) ?? svc
    await runStart(fresh)
  } catch (e) {
    actionError.value = e instanceof Error ? e.message : String(e)
  }
}

async function runStop(id: string) {
  if (busy.value) return
  busy.value = id
  if (verifyResult.value?.id === id) verifyResult.value = null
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
  if (verifyResult.value?.id === id) verifyResult.value = null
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
  const url = publishedLink(svc, store.runtimes[svc.id])
  if (!url) return
  actionError.value = ''
  try {
    await navigator.clipboard.writeText(url)
  } catch (e) {
    actionError.value = errorMessage(e, 'Could not copy the public link.')
    return
  }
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
  const svc = store.services.find((s) => s.id === id)
  const url = svc ? publishedLink(svc, store.runtimes[id]) : ''
  if (!url) return
  verifyingId.value = id
  verifyResult.value = null
  try {
    const res = await store.verifyPublic(id)
    verifyResult.value = { id, url, detail: res.detail }
  } catch (e) {
    verifyResult.value = { id, url, detail: errorMessage(e, 'Could not check the public link.') }
  } finally {
    verifyingId.value = ''
  }
}

function runPrimary(svc: main.PublishedServiceView) {
  const status = publishedPresentation(svc, store.runtimes[svc.id])
  switch (status.primary) {
    case 'start':
      return void runStart(svc)
    case 'retry':
      return isRunning(svc.id) ? void runRestart(svc.id) : void runStart(svc)
    case 'stop':
      return void runStop(svc.id)
    case 'configure_tunnel':
      openEdit(svc)
      return
    case 'consent':
      consentTarget.value = svc
      return
    case 'check_local':
      openDetail(svc.id, 'diagnostics')
      return
    case 'verify_public':
      return void runVerifyPublic(svc.id)
    default:
      return
  }
}

function openMenu(event: MouseEvent, svc: main.PublishedServiceView) {
  const trigger = event.currentTarget as HTMLElement
  const { left, bottom } = trigger.getBoundingClientRect()
  menu.value = { x: left, y: bottom + 4, service: svc, trigger }
}

function closeMenu() {
  const trigger = menu.value?.trigger
  menu.value = null
  trigger?.focus()
}

function menuItems(svc: main.PublishedServiceView): ContextMenuItem[] {
  return [
    { id: 'restart', label: 'Restart', disabled: !!busy.value || !isRunning(svc.id) },
    { id: 'edit', label: 'Edit service' },
    { id: 'diagnostics', label: 'View diagnostics' },
    { id: 'open', label: 'Open public link', disabled: !publishedLink(svc, store.runtimes[svc.id]) },
    { id: 'delete', label: 'Delete service', danger: true, divider: true, disabled: busy.value === svc.id },
  ]
}

function onMenuSelect(id: string) {
  const svc = menu.value?.service
  closeMenu()
  if (!svc) return
  if (id === 'restart') void runRestart(svc.id)
  if (id === 'edit') openEdit(svc)
  if (id === 'diagnostics') openDetail(svc.id, 'diagnostics')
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
  <div class="mx-auto flex w-full max-w-6xl flex-col gap-4">
    <header class="flex flex-wrap items-center gap-3 border-b border-line pb-4">
      <BackButton :to="{ name: 'dashboard' }" />
      <div class="min-w-0 flex-1">
        <h1 class="text-xl font-semibold text-ink">Published services</h1>
        <p class="text-sm text-ink-muted">Share local apps with a public link.</p>
      </div>
      <button type="button" class="btn-brand no-drag" @click="showAdd = true">Add service</button>
    </header>

    <p v-if="store.error" role="alert" class="rounded-lg border border-bad/30 bg-bad/10 px-3 py-2 text-sm text-bad">{{ store.error }}</p>
    <p v-if="actionError" role="alert" class="rounded-lg border border-bad/30 bg-bad/10 px-3 py-2 text-sm text-bad">{{ actionError }}</p>

    <p v-if="!rows.length && store.loading" role="status" class="py-4 text-sm text-ink-muted">Loading services…</p>
    <section v-else-if="!rows.length && !store.error" class="rounded-xl border border-dashed border-line-strong px-6 py-10 text-center">
      <h2 class="text-lg font-semibold text-ink">Publish your first service</h2>
      <p class="mb-4 mt-1 text-sm text-ink-muted">Choose a local app and share it through ngrok or Cloudflare.</p>
      <button type="button" class="btn-brand no-drag" @click="showAdd = true">Add service</button>
    </section>

    <div v-else-if="rows.length" class="grid min-h-0 items-start gap-4" :class="{ 'lg:grid-cols-[minmax(0,1.15fr)_minmax(0,1fr)]': selected }">
      <section :class="{ 'hidden lg:block': selected }" aria-label="Services">
        <div class="mb-2 flex flex-wrap items-baseline justify-between gap-2 px-1 text-xs">
          <h2 class="font-medium text-ink-muted">{{ rows.length }} {{ rows.length === 1 ? 'service' : 'services' }}</h2>
          <p class="flex flex-wrap gap-x-3 gap-y-1">
            <span v-if="counts.ok" class="text-ok">{{ counts.ok }} reachable</span>
            <span v-if="counts.attention" class="text-warn">{{ counts.attention }} need attention</span>
            <span v-if="counts.stopped" class="text-ink-muted">{{ counts.stopped }} stopped</span>
          </p>
        </div>
        <div class="space-y-5">
        <section v-for="group in providerGroups" :key="group.key" :aria-label="`${group.label} services`">
        <div class="mb-2 flex items-center gap-2 px-1">
          <span class="rounded-md px-2 py-0.5 text-xs font-semibold" :class="group.mark">{{ group.label }}</span>
          <span class="text-xs text-ink-muted">{{ group.hint }}</span>
          <span class="ml-auto text-xs tabular-nums text-ink-faint">{{ group.rows.length }}</span>
        </div>
        <ul class="divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface-1">
          <li
            v-for="{ service: svc, status, tone, link, active } in group.rows"
            :key="svc.id"
            class="relative flex items-center gap-3 border-l-2 px-4 py-3 transition-colors"
            :class="detailId === svc.id ? 'border-l-brand bg-brand/8' : 'border-l-transparent hover:bg-surface-2/60'"
          >
            <span class="h-2 w-2 shrink-0 rounded-full" :class="tone.dot" aria-hidden="true" />
            <button
              :id="`publication-row-${svc.id}`"
              type="button"
              class="no-drag min-w-0 flex-1 text-left after:absolute after:inset-0 after:content-[''] focus-visible:outline-none focus-visible:after:rounded-xl focus-visible:after:ring-2 focus-visible:after:ring-brand"
              :aria-current="detailId === svc.id ? 'true' : undefined"
              @click="openDetail(svc.id)"
            >
              <span class="flex items-baseline gap-2">
                <span class="truncate text-sm font-semibold text-ink">{{ svc.name }}</span>
                <span class="shrink-0 text-xs" :class="tone.text">{{ status.label }}</span>
              </span>
              <span class="mt-0.5 block truncate text-xs text-ink-muted">
                {{ svc.originUrl.replace(/^https?:\/\//, '') }}
                <template v-if="link"> → {{ link.replace(/^https:\/\//, '') }}</template>
              </span>
            </button>
            <div class="relative z-10 flex shrink-0 items-center gap-2">
              <button
                v-if="!active && status.primary !== 'none'"
                type="button"
                class="no-drag rounded-lg bg-brand px-3 py-1.5 text-xs font-semibold text-surface-1 hover:bg-brand-strong disabled:opacity-50"
                :disabled="!!busy"
                @click="runPrimary(svc)"
              >
                {{ busy === svc.id ? 'Working…' : primaryActionLabel(status.primary) }}
              </button>
              <div class="text-actions">
                <button
                  v-if="link && active"
                  type="button"
                  :aria-label="`Copy link for ${svc.name}`"
                  @click="copyPublic(svc)"
                >
                  {{ copiedId === svc.id ? 'Copied' : 'Copy link' }}
                </button>
                <button
                  v-if="active"
                  type="button"
                  :disabled="!!busy"
                  :aria-label="`Stop ${svc.name}`"
                  @click="runStop(svc.id)"
                >
                  {{ busy === svc.id ? 'Stopping…' : 'Stop' }}
                </button>
                <button
                  type="button"
                  aria-haspopup="menu"
                  :aria-expanded="menu?.service.id === svc.id"
                  :aria-label="`More actions for ${svc.name}`"
                  @click="openMenu($event, svc)"
                >
                  ⋯
                </button>
              </div>
            </div>
          </li>
        </ul>
        </section>
        </div>
      </section>

      <PublishedServiceDetail
        v-if="selected"
        :service="selected"
        :runtime="selectedRuntime"
        :cloudflared="store.cloudflared"
        :tab="detailTab"
        :busy="!!busy"
        :verifying="verifyingId === selected.id"
        :copied="copiedId === selected.id"
        :verify-detail="selectedCheck"
        @update:tab="detailTab = $event"
        @close="closeDetail"
        @primary="runPrimary(selected)"
        @stop="runStop(selected.id)"
        @restart="runRestart(selected.id)"
        @edit="openEdit(selected)"
        @verify="runVerifyPublic(selected.id)"
        @copy="copyPublic(selected)"
        @open="openPublic(selected)"
        @delete="deleteTarget = selected"
      />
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
      :provider="consentTarget.provider"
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
      @close="closeMenu"
      @select="onMenuSelect"
    />
  </div>
</template>
