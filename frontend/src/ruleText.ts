import type { Condition, Rule } from './api'

/** Describes a rule in Turkish, one line per condition. All lines must hold. */
export function describeRule(rule: Rule): string[] {
  return rule.all_users ? ['Tüm kullanıcılar'] : rule.conditions.map(describeCondition)
}

function describeCondition(condition: Condition): string {
  switch (condition.field) {
    case 'city': {
      const cities = new Intl.ListFormat('tr', {
        type: condition.operator === 'in' ? 'disjunction' : 'conjunction',
      }).format(condition.value)
      return condition.operator === 'in' ? `Şehir: ${cities}` : `Şehir: ${cities} dışında`
    }
    case 'cart_add':
      return `Son ${condition.value} günde sepetine ürün ${condition.operator === 'in_last_days' ? 'ekledi' : 'eklemedi'}`
    case 'purchase':
      return `Son ${condition.value} günde alışveriş ${condition.operator === 'in_last_days' ? 'yaptı' : 'yapmadı'}`
  }
}
