import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { ChannelProgress } from './api'
import SendingDashboard from './SendingDashboard.vue'
import { event, openStream, settle } from './testStream'

const counts = (changes: Partial<ChannelProgress>): ChannelProgress => ({
  channel: 'sms',
  pending: 0,
  sent: 0,
  skipped: 0,
  unknown: 0,
  failed: 0,
  ...changes,
})

beforeEach(() => void vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] }))
afterEach(() => void vi.useRealTimers())

async function openDashboard() {
  const stream = openStream()
  const fetch = vi.fn(async (_url: string, _options: RequestInit): Promise<Response> => stream.response)
  vi.stubGlobal('fetch', fetch)
  const dashboard = mount(SendingDashboard, { props: { campaignId: '7' } })
  await settle()
  const headline = () => dashboard.get('[role="status"]').text()
  return { dashboard, stream, fetch, headline }
}

test('follows the numbers until no message is waiting', async () => {
  const { dashboard, stream, fetch, headline } = await openDashboard()
  expect(fetch.mock.calls[0]?.[0]).toBe('/api/campaigns/7/progress')
  expect(headline()).toBe('Sayılar bekleniyor…')

  const email = counts({ channel: 'email', pending: 268 })
  await stream.send(event('progress', [counts({ pending: 1000, sent: 297 }), email]))
  expect(headline()).toBe('Gönderiliyor…')
  expect(dashboard.get('[data-test="sms-progress"] .sent-count').text()).toBe('297 / 1.297 gönderildi')
  expect(dashboard.get('[data-test="email-progress"] .sent-count').text()).toBe('0 / 268 gönderildi')

  await stream.send(event('progress', [counts({ sent: 1297 }), counts({ channel: 'email', sent: 268 })]))
  expect(headline()).toBe('Gönderim bitti.')
  expect(dashboard.get('[data-test="sms-progress"] .sent-count').text()).toBe('1.297 / 1.297 gönderildi')

  await vi.advanceTimersByTimeAsync(10_000)
  expect(fetch).toHaveBeenCalledOnce()
})

test('shows what became of every message', async () => {
  const { dashboard, stream, headline } = await openDashboard()
  await stream.send(event('progress', [counts({ sent: 90, skipped: 5, unknown: 3, failed: 2 })]))

  expect(headline()).toBe('Gönderim bitti.')
  const rows = dashboard.findAll('.statuses > div')
  expect(rows.map((row) => [row.get('dt').text(), row.get('dd').text()])).toEqual([
    ['✓Gönderildi', '90'],
    ['–İzni yok, atlandı', '5'],
    ['?Sonucu belirsiz', '3'],
    ['✕Gönderilemedi', '2'],
    ['…Sırada', '0'],
  ])
  const bar = dashboard.get('.split-bar')
  expect(bar.attributes('aria-label')).toBe(
    'Gönderildi: 90, İzni yok, atlandı: 5, Sonucu belirsiz: 3, Gönderilemedi: 2, Sırada: 0',
  )
  // A status without messages takes no space in the bar.
  expect(bar.findAll('span').map((part) => [part.classes()[0], part.attributes('style')])).toEqual([
    ['sent', 'flex-grow: 90;'],
    ['skipped', 'flex-grow: 5;'],
    ['unknown', 'flex-grow: 3;'],
    ['failed', 'flex-grow: 2;'],
  ])
})

test.each<[string, () => Promise<Response>]>([
  ['the network fails', () => Promise.reject(new TypeError('network error'))],
  ['a proxy answers with an error page', async () => new Response('<html>', { status: 502 })],
])('keeps the numbers and connects again when %s', async (_, fail) => {
  const { dashboard, stream, fetch, headline } = await openDashboard()
  await stream.send(event('progress', [counts({ pending: 5, sent: 5 })]))

  fetch.mockImplementationOnce(fail)
  await stream.close()
  expect(headline()).toContain('Bağlantı koptu')
  expect(dashboard.get('.sent-count').text()).toBe('5 / 10 gönderildi')
  expect(fetch).toHaveBeenCalledTimes(1)

  await vi.advanceTimersByTimeAsync(2000)
  await settle()
  expect(fetch).toHaveBeenCalledTimes(2)
  expect(headline()).toContain('Bağlantı koptu')

  const second = openStream()
  fetch.mockImplementation(async () => second.response)
  await vi.advanceTimersByTimeAsync(2000)
  await second.send(event('progress', [counts({ pending: 1, sent: 9 })]))
  expect(fetch).toHaveBeenCalledTimes(3)
  expect(headline()).toBe('Gönderiliyor…')
  expect(dashboard.get('.sent-count').text()).toBe('9 / 10 gönderildi')
})

test('stops following when it is closed', async () => {
  const { dashboard, stream, fetch } = await openDashboard()
  await stream.send(event('progress', [counts({ pending: 5 })]))
  expect(fetch.mock.calls[0]?.[1].signal?.aborted).toBe(false)

  dashboard.unmount()
  expect(fetch.mock.calls[0]?.[1].signal?.aborted).toBe(true)

  await stream.close()
  await vi.advanceTimersByTimeAsync(10_000)
  expect(fetch).toHaveBeenCalledOnce()
})
