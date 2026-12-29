import { enableAutoUnmount, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Campaign, Content, Review } from './api'
import BriefScreen from './BriefScreen.vue'
import ContentEditor from './ContentEditor.vue'
import SendingDashboard from './SendingDashboard.vue'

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

// The address names the campaign, and the screen listens to it, so neither must
// leak into the next test.
beforeEach(() => history.replaceState(null, '', '/'))
enableAutoUnmount(afterEach)

async function submitBrief(respond: () => Promise<Response>) {
  const fetch = vi.fn((_url: string, _options: RequestInit) => respond())
  vi.stubGlobal('fetch', fetch)
  // The dashboard has tests of its own. Here it would only send requests.
  const screen = mount(BriefScreen, { global: { stubs: { SendingDashboard: true } } })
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

// Only an unusable answer is a reason to change the brief.
test.each([
  ['llm_failed', 'kitle kuralı'],
  ['llm_unavailable', 'cevap alınamadı'],
])('offers a retry after %s', async (error, message) => {
  let attempts = 0
  const { screen } = await submitBrief(async () =>
    ++attempts === 1 ? Response.json({ error }, { status: 502 }) : created(),
  )
  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain(message))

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

const texts: Content = { sms: 'Selam', email_subject: 'Konu', email_body: 'Metin' }

/** Opens a campaign with texts that are ready for approval. */
async function openReadyCampaign() {
  const { screen, fetch } = await submitBrief(async () => created())
  await vi.waitFor(() => expect(screen.findComponent(ContentEditor).exists()).toBe(true))
  const button = () => screen.get('[data-test="approval"] button')
  expect(button().attributes()).toHaveProperty('disabled')
  screen.findComponent(ContentEditor).vm.$emit('ready', texts)
  await screen.vm.$nextTick()
  fetch.mockClear()
  return { screen, fetch, button }
}

test('approves the numbers and texts on the screen and locks them', async () => {
  const { screen, fetch, button } = await openReadyCampaign()
  let answer = (_: Response) => {}
  fetch.mockImplementation(() => new Promise((resolve) => (answer = resolve)))
  expect(screen.get('[data-test="approval"]').text()).toContain('1.297 SMS ve 268 e-posta')

  await button().trigger('click')

  expect(fetch).toHaveBeenCalledOnce()
  expect(fetch.mock.calls[0]?.[0]).toBe('/api/campaigns/1/approval')
  expect(fetch.mock.calls[0]?.[1].body).toBe(
    JSON.stringify({ counts: { sms: 1297, email: 268 }, content: texts }),
  )
  expect(button().attributes()).toHaveProperty('disabled')
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(true)
  expect(screen.get('form button').attributes()).toHaveProperty('disabled')
  expect(screen.findComponent(SendingDashboard).exists()).toBe(false)

  answer(new Response(null, { status: 204 }))
  await vi.waitFor(() => expect(screen.get('[data-test="approval"]').text()).toContain('onaylandı'))
  expect(screen.find('[data-test="approval"] button').exists()).toBe(false)
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(true)
  expect(screen.findComponent(SendingDashboard).props('campaignId')).toBe('1')

  await screen.get('form button').trigger('click')
  expect(screen.get<HTMLTextAreaElement>('#brief').element.value).toBe('')
  expect(screen.find('[data-test="approval"]').exists()).toBe(false)
})

test('shows the new number and asks again when the audience changed', async () => {
  const { screen, fetch, button } = await openReadyCampaign()
  const counts = { sms: 1296, email: 268 }
  fetch.mockImplementation(async () =>
    Response.json({ error: 'audience_changed', counts }, { status: 409 }),
  )
  await button().trigger('click')

  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain('değişti'))
  expect(screen.get('[data-test="approval"]').text()).toContain('1.296 SMS')
  expect(screen.get('.counts dd').text()).toBe('1.296 adres')
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(false)

  fetch.mockImplementation(async () => new Response(null, { status: 204 }))
  await button().trigger('click')
  expect(JSON.parse(String(fetch.mock.calls[1]?.[1].body))).toMatchObject({ counts })
  await vi.waitFor(() => expect(screen.get('[data-test="approval"]').text()).toContain('onaylandı'))
})

// The campaign may be approved. Editing it or starting it again could end with two
// campaigns for the same people.
test.each<[string, () => Promise<Response>]>([
  ['the answer is lost', () => Promise.reject(new TypeError('network error'))],
  ['the server fails', async () => Response.json({ error: 'internal' }, { status: 500 })],
])('allows only another approval when %s', async (_, respond) => {
  const { screen, fetch, button } = await openReadyCampaign()
  fetch.mockImplementation(respond)
  await button().trigger('click')

  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain('sonucu alınamadı'))
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(true)
  expect(screen.get('form button').attributes()).toHaveProperty('disabled')
  expect(button().attributes()).not.toHaveProperty('disabled')

  fetch.mockImplementation(async () => new Response(null, { status: 204 }))
  await button().trigger('click')
  await vi.waitFor(() => expect(screen.get('[data-test="approval"]').text()).toContain('onaylandı'))
  expect(screen.get('form button').attributes()).not.toHaveProperty('disabled')
})

test('lets the marketer correct a refused approval', async () => {
  const { screen, fetch, button } = await openReadyCampaign()
  fetch.mockImplementation(async () => Response.json({ error: 'invalid_content' }, { status: 422 }))
  await button().trigger('click')
  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain('onaylanamadı'))
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(false)
})

test.each<[string, (opened: Awaited<ReturnType<typeof openReadyCampaign>>) => Promise<void>]>([
  [
    'approving',
    async ({ fetch, button }) => {
      fetch.mockImplementation(async () =>
        Response.json({ error: 'already_approved' }, { status: 409 }),
      )
      await button().trigger('click')
    },
  ],
  [
    'saving',
    async ({ screen }) => {
      screen.findComponent(ContentEditor).vm.$emit('approvedElsewhere')
    },
  ],
])('ends the campaign when %s shows that it was approved elsewhere', async (_, discover) => {
  const opened = await openReadyCampaign()
  await discover(opened)
  const { screen } = opened
  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain('başka bir pencerede'))
  expect(screen.find('[data-test="approval"] button').exists()).toBe(false)
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(true)
  expect(screen.get('form button').text()).toBe('Yeni kampanya')
  // It is being sent, whoever approved it.
  expect(screen.findComponent(SendingDashboard).props('campaignId')).toBe('1')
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

const review: Review = {
  content: texts,
  problems: [],
  lengths: { sms: 5, email_subject: 4, email_body: 5 },
  previews: { named: texts, unnamed: texts },
}

/** Opens the page as a reload does, with the campaign in the address. */
async function reload(respond: () => Promise<Response>) {
  history.replaceState(null, '', '/#7')
  const fetch = vi.fn((_url: string) => respond())
  vi.stubGlobal('fetch', fetch)
  const screen = mount(BriefScreen, { global: { stubs: { SendingDashboard: true } } })
  return { screen, fetch }
}

const saved = (changes: object = {}) =>
  Response.json({ ...campaign, id: '7', brief: 'İstanbul’a yaz', approved: false, review, ...changes })

test('names the campaign in the address until it is given up', async () => {
  const { screen } = await submitBrief(async () => created())
  await vi.waitFor(() => expect(location.hash).toBe('#1'))

  await screen.get('form button').trigger('click')

  expect(location.hash).toBe('')
})

test('brings a draft with its texts back after a reload', async () => {
  const { screen, fetch } = await reload(async () => saved())

  await vi.waitFor(() => expect(screen.find('[data-test="audience"]').exists()).toBe(true))
  expect(fetch.mock.calls).toEqual([['/api/campaigns/7']])
  expect(screen.get<HTMLTextAreaElement>('#brief').element.value).toBe('İstanbul’a yaz')
  expect(screen.get<HTMLTextAreaElement>('#sms').element.value).toBe('Selam')
  const approve = screen.get('[data-test="approval"] button')
  expect(approve.attributes()).not.toHaveProperty('disabled')
  expect(screen.findComponent(SendingDashboard).exists()).toBe(false)
})

// Otherwise the marketer would start the same campaign again, and the same people
// would get two messages.
test('brings an approved campaign with its dashboard back after a reload', async () => {
  const { screen } = await reload(async () => saved({ approved: true }))

  await vi.waitFor(() => expect(screen.get('[data-test="approval"]').text()).toContain('onaylandı'))
  expect(screen.get('[data-test="approval"]').text()).toContain('1.297 SMS')
  expect(screen.find('[data-test="approval"] button').exists()).toBe(false)
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(true)
  expect(screen.findComponent(SendingDashboard).props('campaignId')).toBe('7')
  expect(screen.get('form button').text()).toBe('Yeni kampanya')
})

test('offers no empty form while the campaign of the address cannot be loaded', async () => {
  let attempts = 0
  const { screen } = await reload(async () =>
    ++attempts === 1 ? Response.json({ error: 'internal' }, { status: 500 }) : saved(),
  )
  expect(screen.find('form').exists()).toBe(false)
  await vi.waitFor(() => expect(screen.get('[role="alert"]').text()).toContain('yüklenemedi'))
  expect(screen.find('form').exists()).toBe(false)
  expect(location.hash).toBe('#7')

  await screen.get('[role="alert"] button').trigger('click')

  await vi.waitFor(() => expect(screen.find('[data-test="audience"]').exists()).toBe(true))
})

// The browser does not reload the page when only this part of the address changes.
// The screen would show one campaign under the address of another.
test('opens the other campaign when the address changes', async () => {
  const { screen, fetch } = await reload(async () => saved({ approved: true }))
  await vi.waitFor(() => expect(screen.findComponent(SendingDashboard).exists()).toBe(true))

  fetch.mockImplementation(async () => saved({ id: '8', brief: 'Ankara’ya yaz' }))
  location.hash = '#8'

  await vi.waitFor(() =>
    expect(screen.get<HTMLTextAreaElement>('#brief').element.value).toBe('Ankara’ya yaz'),
  )
  expect(fetch).toHaveBeenLastCalledWith('/api/campaigns/8')
  expect(screen.findComponent(ContentEditor).props('campaignId')).toBe('8')
  expect(screen.findComponent(ContentEditor).props('locked')).toBe(false)
  expect(screen.findComponent(SendingDashboard).exists()).toBe(false)
})

test('starts empty when the campaign of the address does not exist', async () => {
  const { screen } = await reload(async () => Response.json({ error: 'not_found' }, { status: 404 }))
  await vi.waitFor(() => expect(screen.find('form').exists()).toBe(true))
  expect(screen.get<HTMLTextAreaElement>('#brief').element.value).toBe('')
  expect(location.hash).toBe('')
})
