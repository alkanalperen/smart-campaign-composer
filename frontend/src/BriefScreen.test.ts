import { mount, type VueWrapper } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import type { Campaign } from './api'
import BriefScreen from './BriefScreen.vue'
import ContentEditor from './ContentEditor.vue'

const campaign: Campaign = {
  id: '1',
  rule: {
    all_users: false,
    conditions: [
      { field: 'city', operator: 'in', value: ['İstanbul'] },
      { field: 'purchase', operator: 'not_in_last_days', value: 30 },
    ],
  },
  channels: ['sms', 'email'],
  counts: { sms: 1297, email: 268 },
}

const created = (changes: Partial<Campaign> = {}) =>
  Response.json({ ...campaign, ...changes }, { status: 201 })

async function submitBrief(respond: () => Promise<Response>) {
  const fetch = vi.fn((_url: string, _options: RequestInit) => respond())
  vi.stubGlobal('fetch', fetch)
  const screen = mount(BriefScreen)
  await screen.get('textarea').setValue('İstanbul’a yaz')
  await screen.get('form').trigger('submit')
  return { screen, fetch }
}

test('sends the brief and shows the rule with the number of addresses', async () => {
  const { screen, fetch } = await submitBrief(async () => created())

  await vi.waitFor(() => expect(screen.find('[data-test="audience"]').exists()).toBe(true))
  expect(fetch).toHaveBeenCalledOnce()
  expect(fetch.mock.calls[0]?.[0]).toBe('/api/campaigns')
  expect(fetch.mock.calls[0]?.[1].body).toBe('{"brief":"İstanbul’a yaz"}')
  expect(screen.findAll('.rule li').map((line) => line.text())).toEqual([
    'Şehir: İstanbul',
    'Son 30 günde alışveriş yapmadı',
  ])
  expect(screen.findAll('.counts > div').map((count) => count.text())).toEqual([
    'SMS1.297 adres',
    'E-posta268 adres',
  ])
  expect(screen.find('.warning').exists()).toBe(false)
})

test('shows only the selected channel', async () => {
  const { screen } = await submitBrief(async () => created({ channels: ['email'] }))
  await vi.waitFor(() => expect(screen.findAll('.counts dt')).toHaveLength(1))
  expect(screen.get('.counts dt').text()).toBe('E-posta')
})

test('warns when the rule reaches nobody', async () => {
  const { screen } = await submitBrief(async () =>
    created({ channels: ['sms'], counts: { sms: 0, email: 5 } }),
  )
  await vi.waitFor(() => expect(screen.find('.warning').exists()).toBe(true))
  expect(screen.findComponent(ContentEditor).exists()).toBe(false)
})

test('explains what does not fit and shows no audience', async () => {
  const request = '<b>VIP</b> müşteriler'
  const { screen } = await submitBrief(async () =>
    Response.json({ error: 'unsupported', unsupported: [request] }, { status: 422 }),
  )

  await vi.waitFor(() => expect(screen.find('[data-test="unsupported"]').exists()).toBe(true))
  // The text comes from the LLM, so it must appear as text, not as HTML.
  expect(screen.get('[data-test="unsupported"] li').text()).toBe(request)
  expect(screen.find('[data-test="audience"]').exists()).toBe(false)
})

test('offers a retry when the LLM fails', async () => {
  let attempts = 0
  const { screen } = await submitBrief(async () =>
    ++attempts === 1 ? Response.json({ error: 'llm_failed' }, { status: 502 }) : created(),
  )
  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain('kitle kuralı'))

  await screen.get('[role="alert"] button').trigger('click')

  await vi.waitFor(() => expect(screen.find('[data-test="audience"]').exists()).toBe(true))
  expect(screen.find('[role="alert"]').exists()).toBe(false)
})

test('reports an unreachable server', async () => {
  const { screen } = await submitBrief(async () => {
    throw new TypeError('network error')
  })
  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain('ulaşılamadı'))
})

test('cannot be submitted while empty or while waiting for an answer', async () => {
  let answer = (_: Response) => {}
  const { screen } = await submitBrief(() => new Promise((resolve) => (answer = resolve)))
  const button = screen.get('button[type="submit"]')
  expect(button.text()).toBe('Kitle çıkarılıyor…')
  expect(button.attributes()).toHaveProperty('disabled')
  // Text edited now would end up above the result of the old text.
  expect(screen.get('textarea').attributes()).toHaveProperty('readonly')

  answer(Response.json({ error: 'llm_failed' }, { status: 502 }))
  await vi.waitFor(() => expect(button.attributes()).not.toHaveProperty('disabled'))

  await screen.get('textarea').setValue('  ')
  expect(button.attributes()).toHaveProperty('disabled')
})

// Otherwise the marketer could approve an audience that belongs to another text.
test('locks the brief of a campaign until the campaign is given up', async () => {
  const { screen } = await submitBrief(async () => created())
  await vi.waitFor(() => expect(screen.find('[data-test="audience"]').exists()).toBe(true))
  expect(screen.get('#brief').attributes()).toHaveProperty('readonly')
  expect(screen.find('button[type="submit"]').exists()).toBe(false)
  expect(screen.findComponent(ContentEditor).props('campaignId')).toBe('1')

  await screen.get('form button').trigger('click')

  expect(screen.find('[data-test="audience"]').exists()).toBe(false)
  expect(screen.findComponent(ContentEditor).exists()).toBe(false)
  expect(screen.get('#brief').attributes()).not.toHaveProperty('readonly')
})

test.each<[string, (screen: VueWrapper) => Promise<void>]>([
  ['the brief is edited', (screen) => screen.get('#brief').setValue('Ankara’ya yaz')],
  ['the example is used', (screen) => screen.get('button.secondary').trigger('click')],
])('clears an error when %s', async (_, change) => {
  const { screen } = await submitBrief(async () =>
    Response.json({ error: 'unsupported', unsupported: ['VIP'] }, { status: 422 }),
  )
  await vi.waitFor(() => expect(screen.find('[data-test="unsupported"]').exists()).toBe(true))

  await change(screen)

  expect(screen.find('[data-test="unsupported"]').exists()).toBe(false)
})
