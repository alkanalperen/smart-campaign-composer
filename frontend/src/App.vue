<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { usesMockLLM } from './api'
import BriefScreen from './BriefScreen.vue'

const notice = ref('')

onMounted(async () => {
  const mock = await usesMockLLM()
  if (mock === null) notice.value = 'API’ye ulaşılamıyor.'
  else if (mock) notice.value = 'Sahte LLM çalışıyor: sonuçlar Claude’dan gelmiyor.'
})
</script>

<template>
  <main>
    <h1>Smart Campaign Composer</h1>
    <p v-if="notice" class="notice" role="status">{{ notice }}</p>
    <BriefScreen />
  </main>
</template>
