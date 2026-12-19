import { Component, Inject, OnDestroy } from '@angular/core';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { EMPTY, of, Subject } from 'rxjs';
import { expand, finalize, takeUntil } from 'rxjs/operators';
import { CustomerMergeJob, CustomerMergePreview, ManualOrdersService, ManualRecord } from '../../../core/services/manual-orders.service';

export interface CustomerMergeDialogData { clients: ManualRecord[]; operationId?: string; }
export interface CustomerMergeDialogResult { refresh: boolean; completed?: boolean; targetId?: string; }
@Component({ selector: 'app-customer-merge-dialog', templateUrl: './customer-merge-dialog.component.html', styleUrls: ['./customer-operations-dialog.scss'] })
export class CustomerMergeDialogComponent implements OnDestroy {
  targetId = '';
  settingsSources: Record<string, string> = {};
  preview?: CustomerMergePreview;
  job?: CustomerMergeJob;
  reviewed = false;
  busy = false;
  error = '';
  private requestId = crypto.randomUUID();
  private startAttempted = false;
  private destroyed = new Subject<void>();
  constructor(@Inject(MAT_DIALOG_DATA) public data: CustomerMergeDialogData,
    private dialog: MatDialogRef<CustomerMergeDialogComponent, CustomerMergeDialogResult>, private api: ManualOrdersService) {
    if (data.operationId) this.resume(data.operationId);
  }
  get canConfirm(): boolean {
    return !!this.preview && this.reviewed && this.preview.conflicts.every(conflict => !!this.settingsSources[conflict.order_id]);
  }
  changed(reset = false): void {
    this.reviewed = false; this.error = '';
    if (reset) { this.preview = undefined; this.settingsSources = {}; }
  }
  submit(confirm = false): void {
    if (this.busy || !this.targetId || (confirm && !this.canConfirm)) return;
    this.busy = true; this.error = ''; this.dialog.disableClose = true;
    if (confirm) this.startAttempted = true;
    this.api.request<CustomerMergePreview | CustomerMergeJob>('POST', '/customers-manual/merge', {
      client_ids: this.data.clients.map(client => client.id), target_id: this.targetId, settings_sources: { ...this.settingsSources },
      dry_run: !confirm, request_id: this.requestId, ...(confirm ? { preview_token: this.preview!.preview_token } : {})
    }).pipe(takeUntil(this.destroyed)).subscribe({
      next: result => {
        this.busy = false; this.dialog.disableClose = false;
        if (confirm) this.follow(result as CustomerMergeJob);
        else { this.preview = result as CustomerMergePreview; this.reviewed = true; }
      }, error: error => this.fail(error)
    });
  }
  resume(id: string): void {
    if (this.busy) return;
    this.busy = true;
    this.api.request<CustomerMergeJob>('GET', `/customers-manual/merge/${encodeURIComponent(id)}`).pipe(takeUntil(this.destroyed))
      .subscribe({ next: job => { this.busy = false; this.follow(job); }, error: error => this.fail(error) });
  }
  follow(job: CustomerMergeJob): void {
    this.job = job; this.busy = true; this.error = ''; this.dialog.disableClose = true;
    of(job).pipe(
      expand(current => current.status === 'complete' ? EMPTY : this.api.request<CustomerMergeJob>('POST', `/customers-manual/merge/${encodeURIComponent(current.id)}`), 1),
      takeUntil(this.destroyed), finalize(() => { this.busy = false; this.dialog.disableClose = false; })
    ).subscribe({
      next: current => { this.job = current; if (current.status === 'complete') this.dialog.close({ refresh: true, completed: true, targetId: current.target_id }); },
      error: error => this.fail(error)
    });
  }
  private fail(error: { error?: { message?: string } }): void {
    this.error = error?.error?.message || 'Não foi possível concluir. Tente novamente; operações iniciadas podem ser retomadas pela lista de clientes.';
    this.busy = false; this.dialog.disableClose = false; this.reviewed = false;
  }
  close(): void {
    if (this.job) { this.destroyed.next(); this.dialog.close({ refresh: true }); }
    else if (!this.busy) this.dialog.close({ refresh: this.startAttempted || !!this.data.operationId });
  }
  ngOnDestroy(): void { this.destroyed.next(); this.destroyed.complete(); }
}
