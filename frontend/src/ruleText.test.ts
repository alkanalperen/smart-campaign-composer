import { expect, test } from 'vitest'
import type { Condition } from './api'
import { describeRule } from './ruleText'

test.each<[Condition, string]>([
  [{ field: 'city', operator: 'in', value: ['İstanbul'] }, 'Şehir: İstanbul'],
  [{ field: 'city', operator: 'in', value: ['İzmir', 'Van'] }, 'Şehir: İzmir veya Van'],
  [{ field: 'city', operator: 'not_in', value: ['İzmir', 'Van'] }, 'Şehir: İzmir ve Van dışında'],
  [{ field: 'cart_add', operator: 'in_last_days', value: 30 }, 'Son 30 günde sepetine ürün ekledi'],
  [{ field: 'cart_add', operator: 'not_in_last_days', value: 7 }, 'Son 7 günde sepetine ürün eklemedi'],
  [{ field: 'purchase', operator: 'in_last_days', value: 1 }, 'Son 1 günde alışveriş yaptı'],
  [{ field: 'purchase', operator: 'not_in_last_days', value: 30 }, 'Son 30 günde alışveriş yapmadı'],
])('describes %o', (condition, text) => {
  expect(describeRule({ all_users: false, conditions: [condition] })).toEqual([text])
})

test('describes a rule for everyone', () => {
  expect(describeRule({ all_users: true, conditions: [] })).toEqual(['Tüm kullanıcılar'])
})
