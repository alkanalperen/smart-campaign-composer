<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { watchProgress, type ChannelProgress, type Status } from './api'
import { channelNames } from './labels'

const props = defineProps<{ campaignId: string }>()

// The order of the bar and of the list. Waiting messages come last, so the bar
// fills up from the left.
const statuses: { name: Status; label: string; icon: string }[] = [
  { name: 'sent', label: 'Gönderildi', icon: '✓' },
  { name: 'skipped', label: 'İzni yok, atlandı', icon: '–' },
  { name: 'unknown', label: 'Sonucu belirsiz', icon: '?' },
  { name: 'failed', label: 'Gönderilemedi', icon: '✕' },
  { name: 'pending', label: 'Sırada', icon: '…' },
]

const progress = ref<ChannelProgress[]>([])
const connected = ref(true)
const headline = computed(() => {
  if (progress.value.length > 0 && progress.value.every(({ pending }) => pending === 0)) {
    return 'Gönderim bitti.'
  }
  if (!connected.value) return 'Bağlantı koptu. Sayılar bağlantı gelince yenilenecek.'
  return progress.value.length > 0 ? 'Gönderiliyor…' : 'Sayılar bekleniyor…'
})

const abort = new AbortController()
onBeforeUnmount(() => abort.abort())
onMounted(async () => {
  for await (const update of watchProgress(props.campaignId, abort.signal)) {
    connected.value = update !== null
    if (update) progress.value = update
  }
})

const total = (channel: ChannelProgress) =>
  statuses.reduce((sum, { name }) => sum + channel[name], 0)

const summary = (channel: ChannelProgress) =>
  statuses.map(({ name, label }) => `${label}: ${channel[name]}`).join(', ')
</script>

<template>
  <section class="card" data-test="dashboard">
    <h2>Gönderim</h2>
    <p role="status">{{ headline }}</p>
    <div class="sending">
      <div v-for="channel in progress" :key="channel.channel" :data-test="`${channel.channel}-progress`">
        <h3>{{ channelNames[channel.channel] }}</h3>
        <p class="sent-count">
          <strong>{{ channel.sent.toLocaleString('tr') }}</strong> /
          {{ total(channel).toLocaleString('tr') }} gönderildi
        </p>
        <div class="split-bar" role="img" :aria-label="summary(channel)">
          <template v-for="{ name, label } in statuses" :key="name">
            <span
              v-if="channel[name] > 0"
              :class="name"
              :style="{ flexGrow: channel[name] }"
              :title="`${label}: ${channel[name].toLocaleString('tr')}`"
            ></span>
          </template>
        </div>
        <dl class="statuses">
          <div v-for="{ name, label, icon } in statuses" :key="name" :class="{ none: channel[name] === 0 }">
            <dt><span class="status-icon" :class="name" aria-hidden="true">{{ icon }}</span>{{ label }}</dt>
            <dd>{{ channel[name].toLocaleString('tr') }}</dd>
          </div>
        </dl>
      </div>
    </div>
  </section>
</template>
