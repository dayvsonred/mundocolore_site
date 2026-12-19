import { Injectable } from '@angular/core';
import { Observable, from, of } from 'rxjs';
import { concatMap, toArray } from 'rxjs/operators';
import { ManualOrderDocument, ManualOrdersService, ManualRecord } from './manual-orders.service';

export type ManualExportScope = 'all' | 'filtered' | 'selected';
export interface ManualExportSelection { id: string; order_id: string; }
export interface ManualExportRequest {
  clientId: string;
  scope: ManualExportScope;
  orderId?: string;
  filters: Record<string, string>;
  selection: ManualExportSelection[];
  includePaymentData?: boolean;
}

/** Resolves the same saved documents for file and on-page exports. */
@Injectable({ providedIn: 'root' })
export class ManualOrderExportDataService {
  constructor(private api: ManualOrdersService) {}

  documents(request: ManualExportRequest): Observable<ManualOrderDocument[]> {
    const client = encodeURIComponent(request.clientId);
    const path = (order: string) => `/orders-manual/${encodeURIComponent(order)}/clients/${client}/document`;
    if (request.scope === 'selected') {
      if (!request.selection.length) throw new Error('Marque os itens na primeira coluna da tabela antes de exportar os selecionados.');
      const groups = new Map<string, string[]>();
      request.selection.forEach(item => {
        if (!groups.has(item.order_id)) groups.set(item.order_id, []);
        groups.get(item.order_id)!.push(item.id);
      });
      return from([...groups]).pipe(
        concatMap(([order, ids]) => this.api.request<ManualOrderDocument>('POST', path(order), { item_ids: ids, ...(request.includePaymentData ? { include_payment_data: true } : {}) })),
        toArray()
      );
    }
    const filters = request.scope === 'filtered' ? { ...request.filters } : {};
    if (request.includePaymentData) filters['include_payment_data'] = 'true';
    const document = (order: string) => this.api.request<ManualOrderDocument>('GET', path(order), undefined, filters);
    if (request.orderId) return document(request.orderId).pipe(toArray());
    return this.api.request<{ orders: ManualRecord[] }>('GET', `/orders-manual/clients/${client}/order-options`).pipe(
      concatMap(options => {
        const ids = [...new Set((options.orders || []).map(order => order.order_id))];
        return ids.length ? from(ids).pipe(concatMap(document), toArray()) : of([]);
      })
    );
  }
}
