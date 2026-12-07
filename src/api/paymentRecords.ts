import request from './request'
import { buildBackendUrl } from '@/utils/runtimeUrl'

export interface PaymentCorporateOrderSuggestion {
  corporate_order_no: string
  period_label: string
}

export function getPaymentCorporateOrderSuggestion(paymentTime: string, signal: AbortSignal) {
  return request.get<unknown, PaymentCorporateOrderSuggestion>(
    buildBackendUrl('/api/payment-records/corporate-order-suggestion'),
    { params: { payment_time: paymentTime }, signal, timeout: 8000 }
  )
}
