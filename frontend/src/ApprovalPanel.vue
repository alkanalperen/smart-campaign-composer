<script lang="ts">
/**
 * unknown: the answer to an approval was lost. Until a repeated approval settles
 * it, the texts stay locked and no new campaign can be started, because the same
 * people could otherwise get two campaigns.
 */
export type ApprovalState = 'open' | 'sending' | 'unknown' | 'approved' | 'approved_elsewhere'
</script>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { approveCampaign, type Campaign, type Content } from './api'

const props = defineProps<{
  campaign: Campaign
  /** The texts on the screen, or null while they are not ready for approval. */
  content: Content | null
}>()
const state = defineModel<ApprovalState>('state', { required: true })
const emit = defineEmits<{ audienceChanged: [counts: Campaign['counts']] }>()

const problems = {
  audience_changed: 'Kitle bu arada değişti ve hiçbir şey onaylanmadı. Yeni sayı uygunsa tekrar onayla.',
  refused: 'Kampanya onaylanamadı. Metinleri kontrol edip yeniden dene.',
  unknown: 'Onayın sonucu alınamadı. Öğrenmek için tekrar onayla, kampanya iki kez onaylanmaz.',
}
const problem = ref<keyof typeof problems | null>(null)

const units = { sms: 'SMS', email: 'e-posta' }
const summary = computed(() =>
  new Intl.ListFormat('tr').format(
    props.campaign.channels.map(
      (channel) => `${props.campaign.counts[channel].toLocaleString('tr')} ${units[channel]}`,
    ),
  ),
)

async function approve() {
  if (!props.content) return
  state.value = 'sending'
  problem.value = null
  const { id, counts } = props.campaign
  const result = await approveCampaign(id, counts, props.content)
  switch (result.kind) {
    case 'approved':
      state.value = 'approved'
      return
    case 'already_approved':
      state.value = 'approved_elsewhere'
      return
    case 'audience_changed':
      emit('audienceChanged', result.counts)
  }
  problem.value = result.kind
  state.value = result.kind === 'unknown' ? 'unknown' : 'open'
}
</script>

<template>
  <section class="card" data-test="approval">
    <h2>Onay</h2>
    <p v-if="state === 'approved'" role="status">
      Kampanya onaylandı: {{ summary }}. Kitle ve metinler artık değişmez.
    </p>
    <p v-else-if="state === 'approved_elsewhere'" class="warning" role="alert">
      Bu kampanya başka bir pencerede onaylanmış. Buradaki metin onaylanan metinden farklı olabilir.
    </p>
    <template v-else>
      <p v-if="problem" class="warning" role="alert">{{ problems[problem] }}</p>
      <p>
        Onaylarsan <strong>{{ summary }}</strong> gönderilecek. Onaydan sonra kitle ve metinler değişmez.
      </p>
      <p v-if="!content && state === 'open'" class="hint">
        Onaylamak için mesajların sorunsuz ve kaydedilmiş olması gerekir.
      </p>
      <button type="button" :disabled="!content || state === 'sending'" @click="approve">
        {{ state === 'sending' ? 'Onaylanıyor…' : 'Onayla' }}
      </button>
    </template>
  </section>
</template>
