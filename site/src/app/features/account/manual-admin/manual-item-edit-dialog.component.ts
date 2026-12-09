import { Component, Inject, OnDestroy } from '@angular/core';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { Subject } from 'rxjs';
import { finalize, takeUntil } from 'rxjs/operators';
import { ManualItemEdit, ManualItemEditResult, ManualOrdersService, ManualRecord } from '../../../core/services/manual-orders.service';

export interface ManualItemDialogData { order: ManualRecord; item: ManualRecord; }
export interface ManualItemDialogResult { saved?: boolean; refresh?: boolean; }

@Component({
  selector: 'app-manual-item-edit-dialog',
  templateUrl: './manual-item-edit-dialog.component.html',
  styleUrls: ['./manual-item-edit-dialog.component.scss']
})
export class ManualItemEditDialogComponent implements OnDestroy {
  form: { code: string; color: string; size: string; reason: string };
  preview?: ManualItemEditResult;
  busy = false;
  conflict = false;
  error = '';
  private destroyed = new Subject<void>();

  constructor(
    @Inject(MAT_DIALOG_DATA) public data: ManualItemDialogData,
    private dialog: MatDialogRef<ManualItemEditDialogComponent, ManualItemDialogResult>,
    private api: ManualOrdersService
  ) {
    this.form = { code: data.item.code, color: data.item.color, size: data.item.size, reason: '' };
  }

  get valid(): boolean {
    return Object.values(this.form).every(v => !!v?.trim() && v.length <= 200 && !/[\u0000-\u001f\u007f-\u009f]/.test(v)) &&
      [this.form.code, this.form.color, this.form.size].every(v => !v.includes('#')) &&
      ['code', 'color', 'size'].some(k => this.form[k as 'code' | 'color' | 'size'].trim() !== this.data.item[k]);
  }

  changed(): void { this.preview = undefined; this.error = ''; }

  submit(confirm = false): void {
    if (this.busy || this.conflict || !this.valid || (confirm && !this.preview?.preview_token)) return;
    const body: ManualItemEdit = {
      code: this.form.code.trim(), color: this.form.color.trim(), size: this.form.size.trim(), reason: this.form.reason.trim(),
      expected_revision: this.data.item.revision ?? 0, dry_run: !confirm,
      ...(confirm ? { preview_token: this.preview!.preview_token } : {})
    };
    this.busy = true; this.error = ''; this.dialog.disableClose = true;
    this.api.request<ManualItemEditResult>('PATCH', `/orders-manual/${encodeURIComponent(this.data.order.id)}/items/${encodeURIComponent(this.data.item.id)}`, body)
      .pipe(takeUntil(this.destroyed), finalize(() => { this.busy = false; this.dialog.disableClose = this.conflict; }))
      .subscribe({
        next: result => {
          if (confirm) this.dialog.close({ saved: true });
          else this.preview = result;
        },
        error: e => {
          this.preview = undefined;
          this.conflict = e?.status === 409;
          this.error = e?.error?.message || 'Não foi possível salvar. Tente novamente.';
        }
      });
  }

  close(): void { if (!this.busy) this.dialog.close(this.conflict ? { refresh: true } : undefined); }
  ngOnDestroy(): void { this.destroyed.next(); this.destroyed.complete(); }
}
