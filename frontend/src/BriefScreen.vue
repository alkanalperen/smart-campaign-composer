<script setup lang="ts">
import { computed, ref } from 'vue'
import { createCampaign, type Campaign, type Content, type CreateResult } from './api'
import ApprovalPanel, { type ApprovalState } from './ApprovalPanel.vue'
import ContentEditor from './ContentEditor.vue'
import { channelNames } from './labels'
import { describeRule } from './ruleText'
import SendingDashboard from './SendingDashboard.vue'

const example =
  'Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul’daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.'

const failures = {
  invalid_brief: 'Brief boş olamaz, en fazla 1000 karakter olabilir ve yalnızca metin içerebilir.',
  llm_failed: 'Brief’ten geçerli bir kitle kuralı çıkarılamadı.',
  unavailable: 'Sunucuya ulaşılamadı.',
}

const brief = ref('')
const loading = ref(false)
const result = ref<CreateResult | null>(null)
const readyContent = ref<Content | null>(null)
const approval = ref<ApprovalState>('open')

const reachesNobody = computed(() => {
  if (result.value?.kind !== 'created') return false
  const { channels, counts } = result.value.campaign
  return channels.every((channel) => counts[channel] === 0)
})

async function submit() {
  loading.value = true
  result.value = null
  result.value = await createCampaign(brief.value)
  loading.value = false
}

const approved = computed(
  () => approval.value === 'approved' || approval.value === 'approved_elsewhere',
)

function startOver() {
  if (approved.value) brief.value = ''
  result.value = null
  readyContent.value = null
  approval.value = 'open'
}

function updateCounts(counts: Campaign['counts']) {
  if (result.value?.kind === 'created') result.value.campaign.counts = counts
}

function useExample() {
  brief.value = example
  result.value = null
}
</script>

<template>
  <form class="card" @submit.prevent="submit">
    <label for="brief">Kampanyanı anlat</label>
    <p class="hint">Kime, hangi kanaldan, ne göndermek istediğini yaz.</p>
    <!--
      A result belongs to the text it was made from. Editing clears an error, but a
      campaign holds edited messages, so the brief is locked until it is given up.
    -->
    <textarea
      id="brief"
      v-model="brief"
      rows="4"
      maxlength="1000"
      :placeholder="example"
      :readonly="loading || result?.kind === 'created'"
      @input="result = null"
    ></textarea>
    <div v-if="result?.kind === 'created'" class="actions">
      <button
        type="button"
        class="secondary"
        :disabled="approval === 'sending' || approval === 'unknown'"
        @click="startOver"
      >
        {{ approved ? 'Yeni kampanya' : 'Brief’i değiştir' }}
      </button>
    </div>
    <div v-else class="actions">
      <button type="submit" :disabled="loading || !brief.trim()">
        {{ loading ? 'Kitle çıkarılıyor…' : 'Kitleyi çıkar' }}
      </button>
      <button type="button" class="secondary" :disabled="loading" @click="useExample">
        Örnek brief’i kullan
      </button>
    </div>
  </form>

  <div aria-live="polite">
    <section v-if="result?.kind === 'created'" class="card" data-test="audience">
      <h2>Hedef kitle</h2>
      <p class="hint">Aşağıdaki koşulların hepsini sağlayan kullanıcılar:</p>
      <ul class="rule">
        <li v-for="line in describeRule(result.campaign.rule)" :key="line">{{ line }}</li>
      </ul>
      <dl class="counts">
        <div v-for="channel in result.campaign.channels" :key="channel">
          <dt>{{ channelNames[channel] }}</dt>
          <dd>{{ result.campaign.counts[channel].toLocaleString('tr') }} adres</dd>
        </div>
      </dl>
      <p v-if="reachesNobody" class="warning">Bu koşullara uyan ve izni olan kimse yok.</p>
      <p class="hint">
        Birden fazla kullanıcının paylaştığı adres bir kez sayılır. İzni olmayan adresler sayılmaz.
      </p>
    </section>

    <section v-else-if="result?.kind === 'unsupported'" class="card problem" data-test="unsupported">
      <h2>Bu brief onaya gönderilemez</h2>
      <p>Şu istekler karşılanamıyor:</p>
      <ul>
        <li v-for="request in result.requests" :key="request">{{ request }}</li>
      </ul>
      <p>
        Kullanabileceğin koşullar: şehir, son 1-365 günde sepete ürün ekleme, son 1-365 günde
        alışveriş. Kanallar: SMS ve e-posta. Brief’i düzeltip yeniden dene.
      </p>
    </section>

    <section v-else-if="result?.kind === 'failed'" class="card problem" role="alert">
      <p>{{ failures[result.reason] }}</p>
      <button v-if="result.reason !== 'invalid_brief'" type="button" @click="submit">
        Tekrar dene
      </button>
    </section>
  </div>

  <template v-if="result?.kind === 'created' && !reachesNobody">
    <ContentEditor
      :key="result.campaign.id"
      :campaign-id="result.campaign.id"
      :channels="result.campaign.channels"
      :locked="approval !== 'open'"
      @ready="readyContent = $event"
      @approved-elsewhere="approval = 'approved_elsewhere'"
    />
    <ApprovalPanel
      v-model:state="approval"
      :campaign="result.campaign"
      :content="readyContent"
      @audience-changed="updateCounts"
    />
    <SendingDashboard v-if="approved" :campaign-id="result.campaign.id" />
  </template>
</template>
