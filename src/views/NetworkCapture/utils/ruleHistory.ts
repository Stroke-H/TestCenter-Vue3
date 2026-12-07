import type { CaptureRuleDocument } from '../debugTypes'
export interface RuleDifference { field: string; before: string; after: string }
export function compareRuleDocuments(current: CaptureRuleDocument, historical: CaptureRuleDocument): RuleDifference[] {
 const rows: RuleDifference[] = []
 const display = (value: unknown) => value === undefined ? '（不存在）' : typeof value === 'string' ? value : JSON.stringify(value)
 const add = (field: string, before: unknown, after: unknown) => {
  if (JSON.stringify(before) !== JSON.stringify(after)) rows.push({ field, before: display(before), after: display(after) })
 }
 add('规则顺序', current.rules.map(rule => rule.id), historical.rules.map(rule => rule.id))
 add('弱网配置',current.network,historical.network)
 const left = new Map(current.rules.map(rule => [rule.id, rule])), right = new Map(historical.rules.map(rule => [rule.id, rule]))
 for (const id of new Set([...left.keys(), ...right.keys()])) {
  const a = left.get(id), b = right.get(id)
  for (const field of new Set([...Object.keys(a || {}), ...Object.keys(b || {})])) {
   add('规则 ' + id + ' / ' + field, a?.[field as keyof typeof a], b?.[field as keyof typeof b])
  }
 }
 for (const key of new Set([...Object.keys(current.variables), ...Object.keys(historical.variables)])) {
  const ownValue = (values: Record<string,string>) => Object.prototype.hasOwnProperty.call(values,key) ? values[key] : undefined
  add('变量 / ' + key, ownValue(current.variables), ownValue(historical.variables))
 }
 return rows
}
