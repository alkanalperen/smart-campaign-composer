import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Content, Problem, Review } from './api'
import ContentEditor from './ContentEditor.vue'
import { event, openStream, settle } from './testStream'

const texts = (sms: string): Content => ({ sms, email_subject: 'Konu', email_body: 'Metin' })

const reviewOf = (content: Content, problems: Problem[] = []): Review => ({
  content,
  problems,
  lengths: { sms: 42, email_subject: 4, email_body: 5 },
  previews: { named: texts('Selam Ayşe'), unnamed: texts('Selam Değerli müşterimiz') },
})

beforeEach(() => void vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] }))
afterEach(() => void vi.useRealTimers())

async function startWriting(channels: ('sms' | 'email')[] = ['sms', 'email']) {
  const stream = openStream()
  const fetch = vi.fn(async (_url: string, _options: RequestInit): Promise<Response> => stream.response)
  vi.stubGlobal('fetch', fetch)
  const editor = mount(ContentEditor, { props: { campaignId: '7', channels, locked: false, saved: null } })
  await editor.get('button').trigger('click')
  await settle()
  const sms = () => editor.get<HTMLTextAreaElement>('#sms')
  return { editor, stream, fetch, sms }
}

async function openWritten(review = reviewOf(texts('Selam'))) {
  const opened = await startWriting()
  await opened.stream.send(event('done', review))
  opened.fetch.mockClear()
  return opened
}

test('shows the text while it is written, then the checked text', async () => {
  const { editor, stream, fetch, sms } = await startWriting()
  expect(fetch).toHaveBeenCalledWith('/api/campaigns/7/content', expect.objectContaining({ method: 'POST' }))

  await stream.send(event('text', texts('Şu')))
  expect(sms().element.value).toBe('Şu')
  expect(sms().attributes()).toHaveProperty('readonly')
  await stream.send(event('text', texts('Şu an')))
  expect(sms().element.value).toBe('Şu an')
  expect(editor.find('[data-test="preview"]').exists()).toBe(false)

  await stream.send(event('done', reviewOf(texts('Şu an bitti'))))
  expect(sms().element.value).toBe('Şu an bitti')
  expect(sms().attributes()).not.toHaveProperty('readonly')
  expect(editor.get('#sms-check').text()).toBe('42 / 160')
})

test('previews both kinds of recipients', async () => {
  const { editor } = await openWritten()
  expect(editor.get('[data-test="sms-preview"]').text()).toBe('Selam Ayşe')

  await editor.get('input[value="unnamed"]').setValue()

  expect(editor.get('[data-test="sms-preview"]').text()).toBe('Selam Değerli müşterimiz')
})

// The texts come from the LLM, so HTML in them must appear as text.
test('shows HTML in the texts as text', async () => {
  const html = '<img src="x" onerror="alert(1)">'
  const content = { sms: html, email_subject: html, email_body: html }
  const { editor, sms } = await openWritten({
    ...reviewOf(content),
    previews: { named: content, unnamed: content },
  })
  expect(sms().element.value).toBe(html)
  expect(editor.get('[data-test="sms-preview"]').text()).toBe(html)
  expect(editor.get('[data-test="email-preview"]').text()).toBe(html + html)
  expect(editor.find('img').exists()).toBe(false)
})

test('shows only the fields of the selected channel', async () => {
  const { editor, stream } = await startWriting(['sms'])
  await stream.send(event('done', reviewOf(texts('Selam'))))
  expect(editor.findAll('textarea').map((field) => field.attributes('id'))).toEqual(['sms'])
  expect(editor.find('[data-test="email-preview"]').exists()).toBe(false)
})

test('saves an edit after a pause and shows its problems', async () => {
  const { editor, fetch, sms } = await openWritten()
  const problems: Problem[] = [{ field: 'sms', code: 'unknown_variable' }]
  fetch.mockImplementation(async () => Response.json(reviewOf(texts('{{ad}}'), problems)))

  await sms().setValue('{{a')
  await vi.advanceTimersByTimeAsync(300)
  await sms().setValue('{{ad}}')
  await vi.advanceTimersByTimeAsync(300)
  expect(fetch).not.toHaveBeenCalled()
  expect(editor.get('[role="status"]').text()).toBe('Kaydediliyor…')

  await vi.advanceTimersByTimeAsync(100)
  await settle()
  expect(fetch).toHaveBeenCalledOnce()
  expect(fetch.mock.calls[0]?.[1]).toMatchObject({ method: 'PUT', body: JSON.stringify(texts('{{ad}}')) })
  expect(editor.get('[role="status"]').text()).toBe('Kaydedildi')
  expect(editor.get('#sms-check').text()).toContain('Süslü parantez')
  expect(sms().attributes('aria-invalid')).toBe('true')
})

// Two requests at once could arrive in the wrong order and keep the older text.
test('sends text typed during a save only after that save', async () => {
  const { editor, fetch, sms } = await openWritten()
  const answers: ((response: Response) => void)[] = []
  fetch.mockImplementation(() => new Promise((resolve) => answers.push(resolve)))

  await sms().setValue('bir')
  await vi.advanceTimersByTimeAsync(400)
  await sms().setValue('iki')
  await vi.advanceTimersByTimeAsync(400)
  expect(fetch).toHaveBeenCalledOnce()

  answers[0]?.(Response.json(reviewOf(texts('bir'))))
  await settle()
  expect(fetch).toHaveBeenCalledTimes(2)
  expect(fetch.mock.calls[1]?.[1].body).toBe(JSON.stringify(texts('iki')))
  expect(sms().element.value).toBe('iki')
  expect(editor.get('[role="status"]').text()).toBe('Kaydediliyor…')

  answers[1]?.(Response.json(reviewOf(texts('iki'))))
  await settle()
  expect(editor.get('[role="status"]').text()).toBe('Kaydedildi')
})

test('says that a save failed and saves again on request', async () => {
  const { editor, fetch, sms } = await openWritten()
  fetch.mockImplementationOnce(async () => Response.json({ error: 'internal' }, { status: 500 }))
  await sms().setValue('yeni')
  await vi.advanceTimersByTimeAsync(400)
  await settle()
  expect(editor.get('[role="status"]').text()).toBe('Kaydedilemedi')

  fetch.mockImplementation(async () => Response.json(reviewOf(texts('yeni'))))
  await editor.findAll('button').find((button) => button.text() === 'Yeniden kaydet')?.trigger('click')
  await settle()
  expect(editor.get('[role="status"]').text()).toBe('Kaydedildi')
})

test.each<[string, (stream: ReturnType<typeof openStream>) => Promise<void>, string]>([
  ['the LLM fails', (stream) => stream.send(event('error', { error: 'llm_failed' })), 'üretilemedi'],
  ['the LLM is gone', (stream) => stream.send(event('error', { error: 'llm_unavailable' })), 'cevap alınamadı'],
  ['the stream breaks off', (stream) => stream.close(), 'ulaşılamadı'],
])('offers another try when %s', async (_, fail, message) => {
  const { editor, stream } = await startWriting()
  await stream.send(event('text', texts('Yar')))

  await fail(stream)

  expect(editor.get('[role="alert"]').text()).toContain(message)
  expect(editor.find('textarea').exists()).toBe(false)
  expect(editor.get('button').text()).toBe('Mesajları üret')
})

test('asks before it replaces edited texts, and keeps them if writing fails', async () => {
  const { editor, fetch, sms } = await openWritten()
  fetch.mockImplementation(async () => Response.json(reviewOf(texts('benim metnim'))))
  await sms().setValue('benim metnim')
  await vi.advanceTimersByTimeAsync(400)
  await settle()
  fetch.mockClear()
  const confirm = vi.fn(() => false)
  vi.stubGlobal('confirm', confirm)

  await editor.get('.actions button').trigger('click')
  expect(confirm).toHaveBeenCalledOnce()
  expect(fetch).not.toHaveBeenCalled()

  confirm.mockReturnValue(true)
  fetch.mockImplementation(async () => Response.json({ error: 'llm_failed' }, { status: 502 }))
  await editor.get('.actions button').trigger('click')
  await settle()
  expect(editor.get('[role="alert"]').text()).toContain('üretilemedi')
  expect(sms().element.value).toBe('benim metnim')
})

// The backend may have saved the new texts before the connection was lost. Without
// the second save the marketer would approve texts that are not on the screen.
test('saves the texts on the screen again when rewriting breaks off', async () => {
  const { editor, fetch, sms } = await openWritten()
  const stream = openStream()
  fetch.mockImplementation(async (_url, { method }) =>
    method === 'POST' ? stream.response : Response.json(reviewOf(texts('Selam'))),
  )
  await editor.get('.actions button').trigger('click')
  await stream.send(event('text', texts('Başka')))
  expect(sms().element.value).toBe('Başka')

  await stream.close()

  expect(sms().element.value).toBe('Selam')
  expect(fetch.mock.calls.map(([, options]) => options.method)).toEqual(['POST', 'PUT'])
  expect(fetch.mock.calls[1]?.[1].body).toBe(JSON.stringify(texts('Selam')))
  expect(editor.get('[role="status"]').text()).toBe('Kaydedildi')
})

// Otherwise half a text would overwrite the saved one.
test('does not save while the LLM is writing, and keeps an unsaved edit', async () => {
  const { editor, fetch, sms } = await openWritten()
  vi.stubGlobal('confirm', () => true)
  const answers: ((response: Response) => void)[] = []
  fetch.mockImplementation(() => new Promise((resolve) => answers.push(resolve)))
  await sms().setValue('bir')
  await vi.advanceTimersByTimeAsync(400)
  await sms().setValue('iki') // Its timer is still running when the save fails.
  answers[0]?.(Response.json({ error: 'internal' }, { status: 500 }))
  await settle()

  const stream = openStream()
  fetch.mockClear()
  fetch.mockImplementation(async (_url, { method }) =>
    method === 'POST' ? stream.response : Response.json(reviewOf(texts('iki'))),
  )
  await editor.get('.actions button').trigger('click')
  await stream.send(event('text', texts('Yar')))
  await vi.advanceTimersByTimeAsync(400)
  await settle()
  expect(fetch).toHaveBeenCalledOnce()
  expect(editor.findAll('.actions button')).toHaveLength(1)

  await stream.send(event('error', { error: 'llm_failed' }))
  expect(sms().element.value).toBe('iki')
  expect(fetch.mock.calls[1]?.[1].body).toBe(JSON.stringify(texts('iki')))
})

test('stops the LLM when the campaign is given up', async () => {
  const { editor, fetch } = await startWriting()
  const signal = fetch.mock.calls[0]?.[1].signal
  expect(signal?.aborted).toBe(false)

  editor.unmount()

  expect(signal?.aborted).toBe(true)
})

test('offers the texts for approval only while they are saved and free of problems', async () => {
  const { editor, stream, fetch, sms } = await startWriting()
  const offered = () => editor.emitted('ready')?.at(-1)?.[0]
  await stream.send(event('text', texts('Sel')))
  expect(offered()).toBeNull()
  await stream.send(event('done', reviewOf(texts('Selam'))))
  expect(offered()).toEqual(texts('Selam'))

  fetch.mockImplementation(async () =>
    Response.json(reviewOf(texts('{{ad}}'), [{ field: 'sms', code: 'unknown_variable' }])),
  )
  await sms().setValue('{{ad}}')
  expect(offered()).toBeNull()
  await vi.advanceTimersByTimeAsync(400)
  await settle()
  expect(offered()).toBeNull()

  fetch.mockImplementation(async () => Response.json(reviewOf(texts('Düzeldi'))))
  await sms().setValue('Düzeldi')
  await vi.advanceTimersByTimeAsync(400)
  await settle()
  expect(offered()).toEqual(texts('Düzeldi'))

  // After a failed save the backend's version is not the one on the screen.
  fetch.mockImplementation(async () => Response.json({ error: 'internal' }, { status: 500 }))
  await sms().setValue('Kaydedilemeyen')
  await vi.advanceTimersByTimeAsync(400)
  await settle()
  expect(offered()).toBeNull()
})

test('does not offer the old texts for approval while they are rewritten', async () => {
  const { editor, fetch } = await openWritten()
  expect(editor.emitted('ready')?.at(-1)?.[0]).toEqual(texts('Selam'))
  const stream = openStream()
  fetch.mockImplementation(async () => stream.response)

  await editor.get('.actions button').trigger('click')
  await stream.send(event('text', texts('Yar')))

  expect(editor.emitted('ready')?.at(-1)?.[0]).toBeNull()
})

test.each<[string, (opened: Awaited<ReturnType<typeof openWritten>>) => Promise<void>]>([
  [
    'saving',
    async ({ sms }) => {
      await sms().setValue('yeni')
      await vi.advanceTimersByTimeAsync(400)
    },
  ],
  ['rewriting', ({ editor }) => editor.get('.actions button').trigger('click')],
])('reports when %s fails because the campaign was approved elsewhere', async (_, act) => {
  const opened = await openWritten()
  opened.fetch.mockImplementation(async () =>
    Response.json({ error: 'already_approved' }, { status: 409 }),
  )
  await act(opened)
  await settle()
  expect(opened.editor.emitted('approvedElsewhere')).toHaveLength(1)
  expect(opened.editor.find('[role="alert"]').exists()).toBe(false)
})

test('opens saved texts and asks before it replaces them', async () => {
  const confirm = vi.fn(() => false)
  vi.stubGlobal('confirm', confirm)
  const editor = mount(ContentEditor, {
    props: { campaignId: '7', channels: ['sms'], locked: false, saved: reviewOf(texts('Selam')) },
  })

  expect(editor.get<HTMLTextAreaElement>('#sms').element.value).toBe('Selam')
  expect(editor.get('[data-test="sms-preview"]').text()).toBe('Selam Ayşe')
  expect(editor.emitted('ready')?.at(-1)?.[0]).toEqual(texts('Selam'))

  await editor.get('.actions button').trigger('click')
  expect(confirm).toHaveBeenCalledOnce()
})

test('cannot be changed once locked', async () => {
  const { editor, sms } = await openWritten()
  await editor.setProps({ locked: true })
  expect(sms().attributes()).toHaveProperty('readonly')
  expect(editor.findAll('button')).toHaveLength(0)
})
