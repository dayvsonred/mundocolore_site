import { Injectable } from '@angular/core';
import { EMPTY, Observable, throwError, timer } from 'rxjs';
import { expand, reduce, retry, tap } from 'rxjs/operators';
import { ManualOrdersService, ManualPage, ManualRecord } from './manual-orders.service';
import { ConferencePage, ConferenceRow, ConferenceSaveRequest, ConferenceSaveResult, conferenceMoneyText } from '../../features/account/manual-conferences/manual-conference.model';

@Injectable({ providedIn: 'root' })
export class ManualConferencesService {
  constructor(private api: ManualOrdersService) {}

  orders(): Observable<ManualRecord[]> {
    const page = (cursor = '') => this.api.request<ManualPage>('GET', '/orders-manual', undefined, { limit: '100', cursor });
    return page().pipe(expand(result => result.next_cursor ? page(result.next_cursor) : EMPTY, 1),
      reduce((rows: ManualRecord[], result) => rows.concat(result.items), []));
  }

  conference(orderId: string, progress: (count: number) => void = () => {}): Observable<{ rows: ConferenceRow[]; revision: number }> {
    let loaded = 0;
    const page = (cursor = '') => this.api.request<ConferencePage>('GET', `/orders-manual/${encodeURIComponent(orderId)}/conference`, undefined, { limit: '100', cursor });
    return page().pipe(
      expand(result => result.next_cursor ? page(result.next_cursor) : EMPTY, 1),
      tap(result => { loaded += result.items.length; progress(loaded); }),
      reduce((state: { rows: ConferenceRow[]; revision: number }, result) => ({
        revision: result.revision,
        rows: state.rows.concat(result.items.map(row => ({ ...row, costText: conferenceMoneyText(row.cost_price_cents), saleText: conferenceMoneyText(row.sale_price_cents) })))
      }), { rows: [], revision: 0 })
    );
  }

  save(orderId: string, request: ConferenceSaveRequest): Observable<ConferenceSaveResult> {
    return this.api.request<ConferenceSaveResult>('PATCH', `/orders-manual/${encodeURIComponent(orderId)}/conference`, request).pipe(
      // The backend stores request_id and its result atomically, so a network
      // retry cannot apply the same price adjustment twice.
      retry({ count: 1, delay: error => !error.status || error.status >= 500 ? timer(300) : throwError(() => error) })
    );
  }
}
