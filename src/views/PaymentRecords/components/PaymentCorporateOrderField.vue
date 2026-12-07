<script setup lang="ts">
import { computed, shallowRef, useId, watch } from 'vue'
import { getPaymentCorporateOrderSuggestion } from '@/api/paymentRecords'

const props = defineProps<{
  visible: boolean
  editing: boolean
  paymentTime: string
  disabled: boolean
}>()
const orderNo = defineModel<string>({ required: true })
const emit = defineEmits<{ 'loading-change': [loading: boolean] }>()
const hintID = useId()
const manual = shallowRef(false)
const loading = shallowRef(false)
const periodLabel = shallowRef('')
const lookupFailed = shallowRef(false)
let activeRequest: AbortController | undefined

function setLoading(value: boolean) {
  loading.value = value
  emit('loading-change', value)
}

function markManual() {
  manual.value = true
  activeRequest?.abort()
  setLoading(false)
}

const hint = computed(() => {
  if (props.editing) return '修改只影响本条记录；留空可清除已有对公单号。'
  if (manual.value) return '以手动填写的内容为准；清空后，本条不录入对公单号。'
  if (loading.value) return '正在查找同一周期内最近录入的对公单号…'
  if (lookupFailed.value) return '自动带入暂不可用，请手动填写或留空。'
  if (!props.paymentTime) return '选择支付时间后，查找同一周期的对公单号。'
  return orderNo.value ? '已带入同一周期的对公单号，可修改或清空。' : '本周期暂无可带入的单号，可选填；留空不录入飞书该项。'
})

watch(
  () => [props.visible, props.editing, props.paymentTime] as const,
  async ([visible, editing, paymentTime], previous, onCleanup) => {
    if (!visible || editing) return
    if (!previous?.[0]) manual.value = false
    periodLabel.value = ''
    lookupFailed.value = false
    if (!manual.value) orderNo.value = ''
    if (!paymentTime || manual.value) return
    const controller = new AbortController()
    activeRequest = controller
    onCleanup(() => {
      controller.abort()
      if (activeRequest === controller) {
        activeRequest = undefined
        setLoading(false)
      }
    })
    setLoading(true)
    try {
      const result = await getPaymentCorporateOrderSuggestion(paymentTime, controller.signal)
      // Date changes, closure, or user input must win over an older response.
      if (controller.signal.aborted || manual.value) return
      periodLabel.value = result.period_label
      orderNo.value = result.corporate_order_no
    } catch {
      if (!controller.signal.aborted) lookupFailed.value = true
    } finally {
      if (!controller.signal.aborted) setLoading(false)
    }
  },
  { immediate: true }
)
</script>

<template>
  <el-form-item label="对公单号（选填）" prop="corporate_order_no">
    <div class="corporate-order-field">
      <el-input
        v-model="orderNo"
        placeholder="可填写对公单号，或保留同周期自动带入值"
        maxlength="128"
        clearable
        :disabled="disabled"
        :aria-describedby="hintID"
        @input="markManual"
        @compositionstart="markManual"
        @clear="markManual"
      />
      <div :id="hintID" class="corporate-order-hint" role="status" aria-live="polite">
        <span v-if="periodLabel" class="corporate-order-period">{{ periodLabel }} · 北京时间</span>
        <span :class="{ 'corporate-order-warning': lookupFailed }">{{ hint }}</span>
        <span v-if="!editing" class="corporate-order-rule">每月 1～25 日（含 25 日）、26 日～月底分开带入，以支付时间为准。</span>
      </div>
    </div>
  </el-form-item>
</template>

<style scoped>
.corporate-order-field { width: 100%; min-width: 0; }
.corporate-order-hint { display: flex; flex-direction: column; gap: 3px; margin-top: 7px; min-height: 38px; color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5; overflow-wrap: anywhere; }
.corporate-order-period { color: var(--el-color-primary); font-variant-numeric: tabular-nums; }
.corporate-order-rule { font-size: 11px; }
.corporate-order-warning { color: var(--el-color-warning-dark-2); }
</style>
