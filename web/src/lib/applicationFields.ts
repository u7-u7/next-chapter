import { fields, parseProfile } from '../../../browser-extension/profile.js'

export interface ApplicationField { label: string; value: string; selected: boolean }

export function applicationFields(text: string, role?: string): ApplicationField[] {
  const lines = text.split(/[\r\n\t|｜]/).map(line=>line.replace(/\*\*/g, '').replace(/^\s*[•#-]+\s*/, '').trim())
  const values = parseProfile(lines.join('\n'))
  if (role && !/[\r\n]/.test(role)) {
    const title = parseProfile('应聘职位：' + role).get('应聘职位')
    if (title) values.set('应聘职位', title)
  }
  return fields.map(([label]) => ({ label, value: values.get(label) ?? '', selected: false }))
}

export function fieldText(form: ApplicationField[]) {
  return form.filter(field => field.selected && field.value.trim())
    .map(field => field.label + '：' + field.value.replace(/[\r\n\u2028\u2029]+/g, ' ').trim()).join('\n')
}

export function invalidFields(form: ApplicationField[]) {
  const parsed = parseProfile(fieldText(form))
  return form.filter(field => field.selected && parsed.get(field.label) !== field.value.trim()).map(field=>field.label)
}
