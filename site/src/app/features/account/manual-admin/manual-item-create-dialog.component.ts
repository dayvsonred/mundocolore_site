import { Component, Inject, OnDestroy } from '@angular/core';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { EMPTY, Subject } from 'rxjs';
import { expand, finalize, reduce, takeUntil } from 'rxjs/operators';
import { ManualItemCreatePreview, ManualItemCreateRequest, ManualOrdersService, ManualPage, ManualRecord } from '../../../core/services/manual-orders.service';

export interface ManualItemCreateDialogData { client: ManualRecord; orderId?: string; }
@Component({ selector: 'app-manual-item-create-dialog', templateUrl: './manual-item-create-dialog.component.html', styleUrls: ['./customer-operations-dialog.scss'] })
export class ManualItemCreateDialogComponent implements OnDestroy {
  orders: ManualRecord[] = [];
  orderId = '';
  form = { code: '', color: '', size: '', description: '', barcode: '', notes: '', quantity: 1, csv: '0,00', cost: '0,00', spread: 0, mode: 'automatic' as 'automatic' | 'manual', useCSV: false };
  preview?: ManualItemCreatePreview;
  busy = false;
  saving = false;
  error = '';
  private requestId = crypto.randomUUID();
  private destroyed = new Subject<void>();
  constructor(@Inject(MAT_DIALOG_DATA) public data: ManualItemCreateDialogData,
    private dialog: MatDialogRef<ManualItemCreateDialogComponent, { saved: boolean }>, private api: ManualOrdersService) {
    this.orderId = data.orderId || ''; this.loadOrders();
  }
  money(value: string): number | undefined {
    const text = value.trim();
    if (!/^\d+(?:,\d{1,2})?$/.test(text)) return undefined;
    const [whole, fraction = ''] = text.split(',');
    const cents = Number(whole) * 100 + Number(fraction.padEnd(2, '0'));
    return Number.isSafeInteger(cents) && cents <= 100000000000 ? cents : undefined;
  }
  get valid(): boolean {
    return !!this.orderId && [this.form.code, this.form.color, this.form.size].every(text => !!text.trim() && text.length <= 200 && !/[#\u0000-\u001f\u007f]/.test(text)) &&
      Number.isInteger(this.form.quantity) && this.form.quantity >= 1 && this.form.quantity <= 80 && this.money(this.form.csv) !== undefined &&
      (this.form.mode === 'automatic' || (this.money(this.form.cost) !== undefined && this.form.spread != null && Number.isFinite(this.form.spread) && this.form.spread >= 0 && this.form.spread <= 10000 && Math.abs(this.form.spread * 100 - Math.round(this.form.spread * 100)) < .00001));
  }
  changed(): void { this.preview = undefined; this.error = ''; }
  loadOrders(): void {
    this.busy = true; this.error = '';
    const page = (cursor = '') => this.api.request<ManualPage>('GET', '/orders-manual', undefined, { limit: '100', cursor });
    page().pipe(expand(result => result.next_cursor ? page(result.next_cursor) : EMPTY, 1), reduce((all: ManualRecord[], result) => all.concat(result.items), []),
      takeUntil(this.destroyed), finalize(() => this.busy = false)).subscribe({ next: orders => this.orders = orders, error: error => this.error = error?.error?.message || 'Não foi possível carregar os pedidos.' });
  }
  submit(confirm = false): void {
    if (this.busy || !this.valid || (confirm && !this.preview)) return;
    const body: ManualItemCreateRequest = {
      code: this.form.code.trim(), color: this.form.color.trim(), size: this.form.size.trim(), description: this.form.description.trim(), barcode: this.form.barcode.trim(), notes: this.form.notes.trim(),
      quantity: this.form.quantity, value_cents: this.money(this.form.csv)!, use_csv_price: this.form.useCSV, price_mode: this.form.mode,
      ...(this.form.mode === 'manual' ? { cost_price_cents: this.money(this.form.cost), spread_percent: this.form.spread } : {}),
      dry_run: !confirm, request_id: this.requestId, ...(confirm ? { preview_token: this.preview!.preview_token } : {})
    };
    this.busy = true; this.saving = confirm; this.dialog.disableClose = true; this.error = '';
    this.api.request<ManualItemCreatePreview>('POST', `/orders-manual/${encodeURIComponent(this.orderId)}/clients/${encodeURIComponent(this.data.client.id)}/items`, body)
      .pipe(takeUntil(this.destroyed), finalize(() => { this.busy = false; this.dialog.disableClose = false; }))
      .subscribe({ next: result => { if (confirm) this.dialog.close({ saved: true }); else this.preview = result; },
        error: error => { this.error = error?.error?.message || 'Não foi possível salvar. Tente novamente; a mesma inclusão não será duplicada.'; if (error?.status === 409) this.preview = undefined; } });
  }
  close(): void { if (!this.busy) this.dialog.close(); }
  ngOnDestroy(): void { this.destroyed.next(); this.destroyed.complete(); }
}
