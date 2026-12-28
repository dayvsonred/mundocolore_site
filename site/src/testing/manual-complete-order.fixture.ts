import { CompleteManualOrder } from '../app/core/services/manual-order-complete.service';
import { ManualRecord } from '../app/core/services/manual-orders.service';

export function completeOrderFixture(): CompleteManualOrder {
  const items = [
    { id: 'i1', client_id: 'c1', client_name: 'MARIA', order_id: 'o1', code: '001', color: 'AZUL', size: 'P',
      barcode: '0123456789012', brand_name: 'UP-BABY', cost_price_cents: 9000, sale_price_cents: 12001, bipado: true,
      invoices: [{ cEAN: '0123456789012', invoice_key: 'n1' }], payment_allocation: { base_cents: 4000, extra_cents: 1, extra_start: 0 } },
    { id: 'i2', client_id: 'c2', client_name: 'ANA', order_id: 'o1', code: '001', color: 'AZUL', size: 'P',
      brand_name: 'UP-BABY', cost_price_cents: 5000, sale_price_cents: 7400, bipado: false,
      payment_allocation: { base_cents: 3700, extra_cents: 0, extra_start: 0 } }
  ] as unknown as ManualRecord[];
  return { order: { id: 'o1', name: 'VER5', revision: 2 } as ManualRecord, items,
    documents: items.map((item, index) => ({ client_id: item.client_id, customer_name: item.client_name, neighborhood: '',
      order_id: 'o1', order_name: 'VER5', items: [item], installments: index ? 2 : 3, created_at: '', total_sale_price_cents: item.sale_price_cents!,
      payment_data_included: true, installment_schedule: Array.from({ length: index ? 2 : 3 }, (_, n) => ({ number: n + 1,
        amount_cents: index ? 3700 : n ? 4000 : 4001, due_date: ['2026-12-19', '2027-01-19', '2027-02-19'][n] })) })) };
}
