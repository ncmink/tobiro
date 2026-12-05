import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import {
  CreatePublishedService,
  DeletePublishedService,
  DetectCloudflared,
  EventsOn,
  GetPublicationLogs,
  GetPublicationStatus,
  GetPublishedService,
  ListPublishedServices,
  RecordPublicationConsent,
  RestartPublishedService,
  StartPublishedService,
  StopPublishedService,
  UpdatePublishedService,
  VerifyPublicEndpoint,
} from '@/api'
import type { main } from '@/lib/bindings'
import { summarisePublished } from '@/lib/publishedStatus'

export const usePublishedStore = defineStore('published', () => {
  const services = ref<main.PublishedServiceView[]>([])
  const runtimes = ref<Record<string, main.PublishedServiceRuntimeView>>({})
  const cloudflared = ref<main.CloudflaredDetectView | null>(null)
  const loading = ref(false)
  const error = ref('')

  let poll: number | undefined

  const summary = computed(() => summarisePublished(services.value, runtimes.value))

  async function refreshRuntimes(ids?: string[]) {
    const targets = ids ?? services.value.map((s) => s.id)
    await Promise.all(
      targets.map(async (id) => {
        try {
          runtimes.value[id] = await GetPublicationStatus(id)
        } catch {
          // Keep the last observation rather than flashing unknown on transient errors.
        }
      }),
    )
  }

  async function refresh() {
    loading.value = true
    error.value = ''
    try {
      services.value = (await ListPublishedServices()) ?? []
      cloudflared.value = await DetectCloudflared('')
      const live = new Set(services.value.map((s) => s.id))
      for (const id of Object.keys(runtimes.value)) {
        if (!live.has(id)) delete runtimes.value[id]
      }
      await refreshRuntimes()
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e)
    } finally {
      loading.value = false
    }
  }

  async function detail(id: string) {
    const view = await GetPublishedService(id)
    runtimes.value[id] = view.runtime
    return view
  }

  async function create(input: main.PublishedServiceInputView) {
    const created = await CreatePublishedService(input)
    await refresh()
    return created
  }

  async function update(id: string, input: main.PublishedServiceInputView) {
    const updated = await UpdatePublishedService(id, input)
    await refresh()
    return updated
  }

  async function remove(id: string) {
    await DeletePublishedService(id)
    delete runtimes.value[id]
    await refresh()
  }

  async function consent(serviceId: string, provider?: main.PublishedServiceView['provider']) {
    const isNgrok = provider === 'ngrok'
    await RecordPublicationConsent({
      serviceId,
      acknowledgePublication: true,
      acknowledgeTunnelRoutes: !isNgrok,
      acknowledgeExposureScope: isNgrok,
    })
    await refresh()
  }

  async function start(id: string) {
    const view = await StartPublishedService(id)
    runtimes.value[id] = view.runtime
    await refresh()
    return view
  }

  async function stop(id: string) {
    const view = await StopPublishedService(id)
    runtimes.value[id] = view.runtime
    await refresh()
    return view
  }

  async function restart(id: string) {
    const view = await RestartPublishedService(id)
    runtimes.value[id] = view.runtime
    await refresh()
    return view
  }

  async function logs(id: string) {
    return (await GetPublicationLogs(id)) ?? []
  }

  async function status(id: string) {
    const rt = await GetPublicationStatus(id)
    runtimes.value[id] = rt
    return rt
  }

  async function verifyPublic(id: string) {
    const res = await VerifyPublicEndpoint(id)
    await refreshRuntimes([id])
    return res
  }

  function startPolling() {
    if (poll !== undefined) return
    poll = window.setInterval(() => void refresh(), 4000)
  }

  function stopPolling() {
    if (poll !== undefined) {
      window.clearInterval(poll)
      poll = undefined
    }
  }

  function init() {
    EventsOn('publication:changed', () => void refresh())
  }

  return {
    services,
    runtimes,
    summary,
    cloudflared,
    loading,
    error,
    refresh,
    refreshRuntimes,
    detail,
    create,
    update,
    remove,
    consent,
    start,
    stop,
    restart,
    logs,
    status,
    verifyPublic,
    startPolling,
    stopPolling,
    init,
  }
})
