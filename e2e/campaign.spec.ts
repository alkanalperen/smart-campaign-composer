import { expect, test } from '@playwright/test'

interface Message {
  key: string
  channel: 'sms' | 'email'
  to: string
  subject: string
  body: string
}

// The whole application runs behind this test: nginx, the API, two workers, the
// database with the seed data and the mock provider. Only the LLM is a mock. The
// provider fails now and then, so some messages are sent more than once.
test('a campaign goes from the brief to the finished dashboard', async ({ page, request }) => {
  await page.goto('/')
  await expect(page.getByText('Sahte LLM çalışıyor')).toBeVisible()

  await page.getByRole('button', { name: 'Örnek brief’i kullan' }).click()
  await page.getByRole('button', { name: 'Kitleyi çıkar' }).click()
  const audience = page.getByTestId('audience')
  await expect(audience.getByRole('listitem')).toHaveText([
    'Şehir: İstanbul',
    'Son 30 günde sepetine ürün ekledi',
    'Son 30 günde alışveriş yapmadı',
  ])
  // The numbers come from the seed data, so the test reads them from the screen.
  const [sms = 0, email = 0] = (await audience.getByRole('definition').allTextContents()).map(
    (text) => Number.parseInt(text),
  )
  expect(sms).toBeGreaterThan(0)
  expect(email).toBeGreaterThan(0)

  const approve = page.getByRole('button', { name: 'Onayla' })
  await expect(approve).toBeDisabled()
  await page.getByRole('button', { name: 'Mesajları üret' }).click()
  await expect(page.getByText('Kaydedildi')).toBeVisible()
  await expect(page.getByLabel('E-posta metni')).toHaveValue(/%30 indirim/)
  await page.getByLabel('SMS metni').fill('Selam {{first_name}}, sepetin seni bekliyor.')
  await expect(page.getByTestId('sms-preview')).toHaveText('Selam Ayşe, sepetin seni bekliyor.')

  await page.reload()
  await expect(page.getByLabel('SMS metni')).toHaveValue('Selam {{first_name}}, sepetin seni bekliyor.')
  await approve.click()
  const dashboard = page.getByTestId('dashboard')
  await expect(dashboard.getByRole('status')).toHaveText('Gönderim bitti.', { timeout: 60_000 })
  await expect(dashboard.getByTestId('sms-progress')).toContainText(`${sms} / ${sms} gönderildi`)
  await expect(dashboard.getByTestId('email-progress')).toContainText(`${email} / ${email} gönderildi`)

  await page.reload()
  await expect(page.getByTestId('approval')).toContainText(`Kampanya onaylandı: ${sms} SMS`)
  await expect(dashboard.getByRole('status')).toHaveText('Gönderim bitti.')

  expect(await (await request.get('/healthz')).json()).toEqual({ status: 'ok' })
  const metrics = await (await request.get('/metrics')).text()
  expect(metrics).toContain(`\ncampaign_messages{channel="sms",status="sent"} ${sms}\n`)
  expect(metrics).toContain('\ncampaign_llm_answer_duration_seconds_count{call="read_brief",outcome="accepted"} 1\n')

  // The dashboard only repeats what the database says. The provider knows what it
  // really got.
  const messages: Message[] = await (await request.get(`${process.env.PROVIDER_URL}/messages`)).json()
  const texts = messages.filter(({ channel }) => channel === 'sms')
  expect(texts).toHaveLength(sms)
  expect(messages).toHaveLength(sms + email)
  expect(new Set(messages.map(({ channel, to }) => `${channel} ${to}`)).size).toBe(sms + email)
  expect(texts.find(({ to }) => to === '+905000000001')?.body).toBe('Selam Ayşe, sepetin seni bekliyor.')
})
