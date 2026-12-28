import { Injectable } from '@angular/core';
import { defer, EMPTY, from, Observable, of } from 'rxjs';
import { concatMap, expand, map, reduce, toArray } from 'rxjs/operators';
import { ManualOrderDocument, ManualOrdersService, ManualPage, ManualRecord } from './manual-orders.service';

export interface CompleteManualOrder {
  order: ManualRecord;
  items: ManualRecord[];
  documents: (ManualOrderDocument & { client_id: string })[];
}

/** Reads saved data independently of the table's filters, selection and cursor. */
@Injectable({ providedIn: 'root' })
export class ManualOrderCompleteService {
  constructor(private api: ManualOrdersService) {}

  orders(): Observable<ManualRecord[]> {
    const page = (cursor = '') => this.api.request<ManualPage>('GET', '/orders-manual', undefined, { limit: '100', cursor });
    return defer(() => page()).pipe(
      expand(result => result.next_cursor ? page(result.next_cursor) : EMPTY, 1),
      reduce((items: ManualRecord[], result) => items.concat(result.items), [])
    );
  }

  load(orderId: string, payment = false, progress?: (text: string) => void): Observable<CompleteManualOrder> {
    return defer(() => {
      const path = `/orders-manual/${encodeURIComponent(orderId)}`;
      let order: ManualRecord | undefined;
      const seenCursors = new Set<string>();
      const page = (cursor = '') => {
        if (seenCursors.has(cursor)) throw new Error('A paginação se repetiu. Atualize a consulta.');
        seenCursors.add(cursor);
        return this.api.request<ManualPage>('GET', path, undefined, { limit: '100', cursor });
      };
      const check = (record?: ManualRecord) => {
        if (!record || record.id !== orderId || (order && record.revision !== order.revision)) {
          throw new Error('O pedido foi alterado durante a consulta. Gere os dados novamente.');
        }
      };
      return page().pipe(
        expand(result => result.next_cursor ? page(result.next_cursor) : EMPTY, 1),
        reduce((items: ManualRecord[], result) => {
          check(result.record); order = result.record;
          const loaded = items.concat(result.items);
          progress?.(`Recuperando o pedido completo: ${loaded.length} itens carregados…`);
          return loaded;
        }, []),
        concatMap(items => {
          const keys = new Set(items.map(item => item.id));
          if (keys.size !== items.length || items.some(item => !item.id || !item.client_id)) {
            throw new Error('Itens inconsistentes no pedido. Atualize a consulta.');
          }
          const snapshot: CompleteManualOrder = { order: order!, items, documents: [] };
          if (!payment || !items.length) return of(snapshot);
          const clients = [...new Set(items.map(item => item.client_id))];
          let completed = 0;
          return from(clients).pipe(
            concatMap(client => this.api.request<ManualOrderDocument>('GET', `${path}/clients/${encodeURIComponent(client)}/document`, undefined,
              { include_payment_data: 'true' }).pipe(map(doc => {
              const expected = items.filter(item => item.client_id === client);
              const returned = new Map(doc.items.map(item => [item.id, item]));
              if (doc.order_id !== orderId || returned.size !== expected.length || doc.items.length !== expected.length ||
                expected.some(item => returned.get(item.id)?.sale_price_cents !== item.sale_price_cents)) {
                throw new Error('Os itens ou valores mudaram durante a consulta. Gere os dados novamente.');
              }
              progress?.(`Recuperando parcelas: ${++completed} de ${clients.length} clientes…`);
              return { ...doc, client_id: client };
            }))),
            toArray(),
            map(documents => ({ ...snapshot, documents }))
          );
        }),
        // Do not export a mixture of pages if the order changed while reading.
        concatMap(snapshot => this.api.request<ManualPage>('GET', path, undefined, { limit: '1' }).pipe(map(result => {
          check(result.record);
          return snapshot;
        })))
      );
    });
  }
}
