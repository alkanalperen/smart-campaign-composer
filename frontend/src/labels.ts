import type { Channel } from './api'

export const channelNames: Record<Channel, string> = { sms: 'SMS', email: 'E-posta' }

/** Another brief would not help, so this does not blame the brief. */
export const llmUnavailable =
  'Claude’dan cevap alınamadı. Biraz sonra tekrar dene, sürerse API anahtarını kontrol et.'
