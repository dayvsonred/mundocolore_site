import { Injectable } from '@angular/core';
import { HttpClient, HttpHeaders, HttpParams } from '@angular/common/http';
import { Observable } from 'rxjs';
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
  cost_price_cents?: number;
  sale_price_cents?: number;
  spread_percent?: number;
  price_source?: string;
  price_invoice_key?: string;
  installments?: number;
  bipado: boolean;
  bipado_at: string;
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
  request<T>(method: string, path: string, body?: unknown, filters: Record<string, string> = {}): Observable<T> {
    let params = new HttpParams();
    Object.entries(filters).forEach(([key, value]) => { if (value) params = params.set(key, value); });
    return this.http.request<T>(method, `${environment.apiUrl}${path}`, {
      body, params, headers: new HttpHeaders({ Authorization: `Bearer ${this.auth.getToken()}` })
    });
  }
}
