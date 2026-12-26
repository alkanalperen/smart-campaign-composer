<script setup lang="ts">
import { onMounted, ref } from 'vue'

const status = ref('API kontrol ediliyor…')

onMounted(async () => {
  status.value = (await isApiReady()) ? 'API hazır' : 'API’ye ulaşılamıyor'
})

async function isApiReady(): Promise<boolean> {
  try {
    const response = await fetch('/healthz')
    const body = await response.json()
    return response.ok && body.status === 'ok'
  } catch {
    return false
  }
}
</script>

<template>
  <main>
    <h1>Smart Campaign Composer</h1>
    <p role="status">{{ status }}</p>
  </main>
</template>
