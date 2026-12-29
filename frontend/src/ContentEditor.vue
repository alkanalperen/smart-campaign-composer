<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import {
  saveContent,
  writeContent,
  type Channel,
  type Content,
  type Problem,
  type Review,
  type SaveResult,
} from './api'
import { llmUnavailable } from './labels'

const props = defineProps<{
  campaignId: string
  channels: Channel[]
  /** Set from the moment of approval, when the texts can no longer change. */
  locked: boolean
  /** The texts from before a reload, or null if there are none. */
  saved: Review | null
}>()
const emit = defineEmits<{
  /** The texts that can be approved, or null while they cannot. */
  ready: [content: Content | null]
  approvedElsewhere: []
}>()

const saveDelay = 400
const variable = '{{first_name}}'

const allFields: {
  name: keyof Content
  channel: Channel
  label: string
  limit: number
  rows: number
}[] = [
  { name: 'sms', channel: 'sms', label: 'SMS metni', limit: 160, rows: 3 },
  { name: 'email_subject', channel: 'email', label: 'E-posta konusu', limit: 80, rows: 1 },
  { name: 'email_body', channel: 'email', label: 'E-posta metni', limit: 5000, rows: 9 },
]
const fields = computed(() => allFields.filter((field) => props.channels.includes(field.channel)))

const problemTexts: Record<Problem['code'], string> = {
  empty: 'Bu alan boş olamaz.',
  too_long: 'Metin çok uzun. En uzun ad yazıldığında sınırı aşıyor.',
  unknown_variable: `Süslü parantez yalnızca ${variable} değişkeninde kullanılabilir.`,
}

const failures = {
  llm_failed: 'Mesajlar üretilemedi.',
  llm_unavailable: llmUnavailable,
  unavailable: 'Sunucuya ulaşılamadı.',
}

const noTexts: Content = { sms: '', email_subject: '', email_body: '' }
const texts = reactive<Content>({ ...(props.saved?.content ?? noTexts) })
const review = ref<Review | null>(props.saved)
const writing = ref(false)
const failure = ref<keyof typeof failures | null>(null)
const saveState = ref<'saved' | 'saving' | 'failed'>('saved')
const previewed = ref<keyof Review['previews']>('named')
const preview = computed(() => review.value?.previews[previewed.value])

watch(
  () =>
    review.value &&
    !writing.value &&
    saveState.value === 'saved' &&
    review.value.problems.length === 0
      ? review.value.content
      : null,
  (content) => emit('ready', content),
  { immediate: true },
)

// After a reload nobody knows any more who wrote the texts.
let editedByHand = props.saved !== null
let saveTimer: ReturnType<typeof setTimeout> | undefined
let sending = false
const abort = new AbortController()

onBeforeUnmount(() => {
  clearTimeout(saveTimer)
  abort.abort()
})

async function write() {
  if (editedByHand && !confirm('Yaptığın düzenlemeler silinecek. Mesajlar baştan yazılsın mı?')) {
    return
  }
  clearTimeout(saveTimer)
  const before = { ...texts }
  writing.value = true
  failure.value = null
  Object.assign(texts, noTexts)
  const result = await writeContent(
    props.campaignId,
    (soFar) => Object.assign(texts, soFar),
    abort.signal,
  )
  if (result.kind === 'done') {
    review.value = result.review
    Object.assign(texts, result.review.content)
    editedByHand = false
    saveState.value = 'saved'
    writing.value = false
    return
  }

  Object.assign(texts, before)
  writing.value = false
  if (result.reason === 'already_approved') {
    emit('approvedElsewhere')
    return
  }
  failure.value = result.reason
  // The connection may have failed after the backend saved the new texts. Saving
  // again makes sure that the backend has the texts on the screen.
  if (review.value) await save()
}

function edited() {
  editedByHand = true
  saveState.value = 'saving'
  clearTimeout(saveTimer)
  saveTimer = setTimeout(save, saveDelay)
}

// Only one request runs at a time, so an older text cannot overwrite a newer one.
// Text typed while a request is running is sent right after it.
async function save() {
  if (sending || writing.value) return
  sending = true
  saveState.value = 'saving'
  let sent: Content
  let result: SaveResult
  do {
    sent = { ...texts }
    result = await saveContent(props.campaignId, sent)
    if (result.kind === 'saved') review.value = result.review
  } while (result.kind === 'saved' && fields.value.some(({ name }) => sent[name] !== texts[name]))
  saveState.value = result.kind
  sending = false
  if (result.kind === 'failed' && result.reason === 'already_approved') emit('approvedElsewhere')
}

function problemsOf(field: keyof Content): string[] {
  const problems = review.value?.problems ?? []
  return problems.filter((p) => p.field === field).map((p) => problemTexts[p.code])
}
</script>

<template>
  <section class="card">
    <h2>Mesajlar</h2>

    <div v-if="failure" class="problem-text" role="alert">{{ failures[failure] }}</div>

    <template v-if="writing || review">
      <p class="hint">Alıcının adı için {{ variable }} yaz. Adı bilinmeyene “Değerli müşterimiz” yazılır.</p>
      <div v-for="field in fields" :key="field.name" class="field">
        <label :for="field.name">{{ field.label }}</label>
        <textarea
          :id="field.name"
          v-model="texts[field.name]"
          :rows="field.rows"
          :maxlength="field.limit * 2"
          :readonly="writing || locked"
          :aria-invalid="!writing && problemsOf(field.name).length > 0"
          :aria-describedby="`${field.name}-check`"
          @input="edited"
        ></textarea>
        <div v-if="!writing && review" :id="`${field.name}-check`" class="check">
          <span class="count">{{ review.lengths[field.name] }} / {{ field.limit }}</span>
          <span v-for="problem in problemsOf(field.name)" :key="problem" class="problem-text">
            {{ problem }}
          </span>
        </div>
      </div>
      <p class="hint">Karakter sayısı, kayıtlı en uzun ad yazılmış gibi hesaplanır.</p>
    </template>

    <div v-if="!locked" class="actions">
      <button
        type="button"
        :class="{ secondary: review }"
        :disabled="writing || saveState === 'saving'"
        @click="write"
      >
        {{ writing ? 'Yazılıyor…' : review ? 'Baştan yaz' : 'Mesajları üret' }}
      </button>
      <button v-if="saveState === 'failed' && !writing" type="button" @click="save">Yeniden kaydet</button>
      <span v-if="review && !writing" class="save-state" role="status">
        {{ { saved: 'Kaydedildi', saving: 'Kaydediliyor…', failed: 'Kaydedilemedi' }[saveState] }}
      </span>
    </div>
  </section>

  <section v-if="preview && !writing" class="card" data-test="preview">
    <h2>Önizleme</h2>
    <fieldset class="choices">
      <legend class="hint">Alıcı</legend>
      <label><input v-model="previewed" type="radio" value="named" /> Adı Ayşe</label>
      <label><input v-model="previewed" type="radio" value="unnamed" /> Adı bilinmiyor</label>
    </fieldset>
    <div v-if="channels.includes('sms')" class="message" data-test="sms-preview">{{ preview.sms }}</div>
    <div v-if="channels.includes('email')" class="message email" data-test="email-preview">
      <strong>{{ preview.email_subject }}</strong>
      <div>{{ preview.email_body }}</div>
    </div>
  </section>
</template>
