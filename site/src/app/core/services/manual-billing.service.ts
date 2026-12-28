import { Injectable } from '@angular/core';
import { defer, EMPTY, Observable } from 'rxjs';
import { expand, last, reduce } from 'rxjs/operators';
import { ManualOrdersService } from './manual-orders.service';

export interface BillingPixKey { id: string; label: string; kind: 'pix' | 'cnpj'; value: string; }
export interface BillingContact { id: string; label: string; phone: string; client_id: string; }
export interface BillingContacts { client_id: string; client_name: string; revision: number; primary_phone: string; items: BillingContact[]; }
export interface BillingRecord { order_id: string; client_id: string; item_id: string; installment: number; amount_cents: number; due_date: string;
  event_id: string; recorded_at: string; source: 'copy' | 'whatsapp'; created_by: string; }
export interface BillingAction { id: string; order_id: string; source: 'copy' | 'whatsapp'; recorded_at: string; row_count: number; total_cents: number;
  phone: string; recipient_client_id: string; created_by: string; message?: string; status?: 'pending' | 'complete'; }
export interface BillingActionRequest { request_id: string; source: 'copy' | 'whatsapp'; message: string; pix: string; pix_key_id: string;
  phone: string; recipient_client_id: string; expected_order_revision: number;
  rows: { client_id: string; item_id: string; installment: number; amount_cents: number; due_date: string }[]; }

export function whatsappPhone(value: string): string {
  const raw = value.trim();
  if (!/^\+?[0-9(). \-]+$/.test(raw)) return '';
  let digits = raw.replace(/\D/g, '');
  const international = raw.startsWith('+') || digits.startsWith('00');
  if (digits.startsWith('00')) digits = digits.slice(2);
  if (!international && (digits.length === 10 || digits.length === 11)) digits = '55' + digits;
  return digits.length < 8 || digits.length > 15 || digits.startsWith('0') || (!international && digits.length < 12) ? '' : digits;
}
export function whatsappMessageLink(phone: string, message: string): string {
  const normalized = whatsappPhone(phone);
  return normalized && message ? `https://wa.me/${normalized}?text=${encodeURIComponent(message)}` : '';
}
export function billingRecordKey(record: Pick<BillingRecord, 'order_id' | 'client_id' | 'item_id' | 'installment'>): string {
  return JSON.stringify([record.order_id, record.client_id, record.item_id, record.installment]);
}

@Injectable({ providedIn: 'root' })
export class ManualBillingService {
  constructor(private api: ManualOrdersService) {}
  keys(): Observable<{ items: BillingPixKey[] }> { return this.api.request('GET', '/orders-manual/billing/pix-keys'); }
  saveKey(input: Omit<BillingPixKey, 'id'>): Observable<BillingPixKey> { return this.api.request('POST', '/orders-manual/billing/pix-keys', input); }
  contacts(client: string): Observable<BillingContacts> { return this.api.request('GET', `/customers-manual/${encodeURIComponent(client)}/whatsapp-contacts`); }
  saveContact(client: string, input: { label: string; phone: string; expected_revision: number }): Observable<BillingContacts> {
    return this.api.request('POST', `/customers-manual/${encodeURIComponent(client)}/whatsapp-contacts`, input);
  }
  records(order: string): Observable<BillingRecord[]> {
    return defer(() => {
      const cursors = new Set<string>();
      const page = (cursor = '') => {
        if (cursors.has(cursor)) throw new Error('Paginação de cobranças repetida. Atualize a página.');
        cursors.add(cursor);
        return this.api.request<{ items: BillingRecord[]; next_cursor: string }>('GET', `/orders-manual/${encodeURIComponent(order)}/billing-records`, undefined, { limit: '100', cursor });
      };
      return page().pipe(expand(result => result.next_cursor ? page(result.next_cursor) : EMPTY, 1),
        reduce((rows: BillingRecord[], result) => rows.concat(result.items), []));
    });
  }
  record(order: string, input: BillingActionRequest): Observable<BillingAction> {
    const save = () => this.api.request<BillingAction>('POST', `/orders-manual/${encodeURIComponent(order)}/billing-actions`, input);
    return defer(save).pipe(expand(result => result.status === 'pending' ? save() : EMPTY, 1), last());
  }
  history(order: string, cursor = ''): Observable<{ items: BillingAction[]; next_cursor: string }> {
    return this.api.request('GET', `/orders-manual/${encodeURIComponent(order)}/billing-actions`, undefined, { limit: '20', cursor });
  }
  action(order: string, id: string): Observable<BillingAction> { return this.api.request('GET', `/orders-manual/${encodeURIComponent(order)}/billing-actions/${encodeURIComponent(id)}`); }
}
