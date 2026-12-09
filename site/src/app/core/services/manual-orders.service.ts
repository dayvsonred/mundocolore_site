import { Injectable } from '@angular/core';
import { HttpClient, HttpHeaders, HttpParams } from '@angular/common/http';
import { EMPTY, Observable } from 'rxjs';
import { expand, reduce } from 'rxjs/operators';
import { environment } from '../../../environments/environment';
import { AuthenticationService } from './auth.service';

export interface ManualRecord {
  [key: string]: any;
  id: string;
  name: string;
  status: string;
  brand: string;
  year: string;
  collection: string;
  collection_key: string;
  key: string;
  filename: string;
  created_at: string;
  phone: string;
  email: string;
  postal_code: string;
  street: string;
  number: string;
  complement: string;
  neighborhood: string;
  city: string;
  state: string;
  notes: string;
  client_id: string;
  client_name: string;
  order_id: string;
  order_name: string;
  code: string;
  color: string;
  size: string;
  value_cents: number;
  use_csv_price?: boolean;
  sale_base_cents?: number;
  sale_base_source?: string;
  cost_price_cents?: number;
  sale_price_cents?: number;
  spread_percent?: number;
  price_source?: string;
  price_invoice_key?: string;
  installments?: number;
  installment_start_date?: string;
  fixed_due_day?: boolean;
  schedule_source?: string;
  schedule_revision?: number;
  receipt_settings_revision?: number;
  bipado: boolean;
  bipado_at: string;
  revision?: number;
  edit_blocked_reason?: string;
  reservation_id?: string;
  cEAN: string;
  cProd: string;
  xProd: string;
  qCom: string;
  item_count: number;
  row_count: number;
  client_count: number;
  header: any;
  invoices: ManualRecord[];
}
export interface ManualPage {
  items: ManualRecord[];
  next_cursor: string;
  record?: ManualRecord;
  imports?: ManualRecord[];
  client?: ManualRecord;
}
export interface InstallmentEntry { number: number; amount_cents: number; due_date: string; }
export interface ManualOrderDocument {
  customer_name: string;
  neighborhood: string;
  order_name: string;
  order_id: string;
  items: ManualRecord[];
  total_sale_price_cents: number;
  installments: number;
  created_at: string;
  orders?: ManualOrderDocument[];
  export_scope?: 'selected';
  installment_start_date?: string;
  fixed_due_day?: boolean;
  installment_schedule?: InstallmentEntry[];
}
export interface ManualItemEdit {
  code: string;
  color: string;
  size: string;
  reason: string;
  expected_revision: number;
  dry_run: boolean;
  preview_token?: string;
}
export interface ManualItemEditResult {
  item: ManualRecord;
  before?: ManualRecord;
  preview_token?: string;
}
export interface ImportPreview {
  preview?: { total_rows: number; rows: any[]; clients: string[]; errors: string[]; repeated_rows: number };
  invoice?: { key: string; header: any; items: ManualRecord[]; warnings: string[] };
  client_candidates?: Record<string, ManualRecord[]>;
  already_imported: boolean;
  row_count?: number;
  item_count?: number;
}

@Injectable({ providedIn: 'root' })
export class ManualOrdersService {
  constructor(private http: HttpClient, private auth: AuthenticationService) {}
  allClientItems(clientId: string, filters: Record<string, string>): Observable<ManualRecord[]> {
    const page = (cursor = '') => this.request<ManualPage>('GET', `/orders-manual/clients/${encodeURIComponent(clientId)}/orders`, undefined, { ...filters, limit: '100', cursor });
    return page().pipe(
      expand(result => result.next_cursor ? page(result.next_cursor) : EMPTY, 1),
      reduce((items: ManualRecord[], result) => [...items, ...result.items], [])
    );
  }
  request<T>(method: string, path: string, body?: unknown, filters: Record<string, string> = {}): Observable<T> {
    let params = new HttpParams();
    Object.entries(filters).forEach(([key, value]) => { if (value) params = params.set(key, value); });
    return this.http.request<T>(method, `${environment.apiUrl}${path}`, {
      body, params, headers: new HttpHeaders({ Authorization: `Bearer ${this.auth.getToken()}` })
    });
  }
}
