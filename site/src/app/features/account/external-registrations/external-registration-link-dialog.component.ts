import { Component, Inject, OnDestroy, OnInit } from '@angular/core';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { forkJoin, Subject } from 'rxjs';
import { takeUntil } from 'rxjs/operators';
import { EXTERNAL_FIELDS, ExternalField, ExternalRegistration } from '../../../core/services/external-registration.model';
import { ExternalRegistrationsService } from '../../../core/services/external-registrations.service';
import { ManualRecord } from '../../../core/services/manual-orders.service';

@Component({ selector: 'app-external-registration-link-dialog', templateUrl: './external-registration-link-dialog.component.html', styleUrls: ['./external-registrations.scss'] })
export class ExternalRegistrationLinkDialogComponent implements OnInit, OnDestroy {
  readonly fields = EXTERNAL_FIELDS;
  submission?: ExternalRegistration;
  customer?: ManualRecord;
  customers: ManualRecord[] = [];
  filters: Record<string, string> = {};
  private appliedFilters: Record<string, string> = {};
  choices: Partial<Record<ExternalField, boolean>> = {};
  next = '';
  busy = false;
  searching = false;
  error = '';
  searchError = '';
  reviewed = false;
  stale = false;
  private destroyed = new Subject<void>();
  constructor(@Inject(MAT_DIALOG_DATA) public data: { id: string }, private api: ExternalRegistrationsService,
    private dialog: MatDialogRef<ExternalRegistrationLinkDialogComponent, boolean>) {}
  ngOnInit(): void { this.refresh(); this.search(); }
  refresh(): void {
    if (this.busy) return;
    this.busy = true; this.error = ''; this.customer = undefined; this.reviewed = false; this.choices = {};
    this.api.detail(this.data.id).pipe(takeUntil(this.destroyed)).subscribe({
      next: result => { this.submission = result; this.busy = false; this.stale = false; }, error: err => this.fail(err)
    });
  }
  search(more = false): void {
    if (this.searching) return;
    this.searching = true; this.searchError = '';
    if (!more) this.appliedFilters = { ...this.filters };
    this.api.customers({ ...this.appliedFilters, cursor: more ? this.next : '' }).pipe(takeUntil(this.destroyed)).subscribe({
      next: result => { this.customers = more ? [...this.customers, ...result.items] : result.items; this.next = result.next_cursor; this.searching = false; },
      error: err => { this.searching = false; this.searchError = err?.error?.message || 'Não foi possível pesquisar as clientes.'; }
    });
  }
  choose(client: ManualRecord): void {
    if (this.busy || this.submission?.status !== 'pending') return;
    this.busy = true; this.error = ''; this.reviewed = false; this.customer = undefined; this.choices = {};
    forkJoin({ submission: this.api.detail(this.data.id), customer: this.api.customer(client.id) }).pipe(takeUntil(this.destroyed)).subscribe({
      next: result => {
        this.busy = false; this.submission = result.submission; this.stale = false;
        if (this.submission.status !== 'pending') return;
        if (result.customer.merged_into || result.customer.merge_operation_id) { this.error = 'Esta cliente está sendo unificada ou foi arquivada. Escolha a cliente de destino atual.'; return; }
        this.customer = result.customer;
        this.fields.forEach(field => this.choices[field.key] = !!this.submission![field.key] && !String(this.customer![field.key] || '').trim());
      }, error: err => this.fail(err)
    });
  }
  changed(): void { this.reviewed = false; }
  get selectedFields(): ExternalField[] { return this.fields.filter(field => this.choices[field.key] && !!this.submission?.[field.key]).map(field => field.key); }
  confirm(): void {
    if (this.busy || !this.reviewed || this.stale || !this.customer || !this.submission || this.submission.status !== 'pending') return;
    this.busy = true; this.error = ''; this.dialog.disableClose = true;
    this.api.link(this.submission, this.customer, this.selectedFields).pipe(takeUntil(this.destroyed)).subscribe({
      next: () => { this.busy = false; this.dialog.disableClose = false; this.dialog.close(true); }, error: err => this.fail(err)
    });
  }
  private fail(err: any): void {
    this.busy = false; this.dialog.disableClose = false;
    this.stale = err?.status === 409; this.reviewed = false;
    this.error = err?.error?.message || 'Não foi possível concluir. Confira sua conexão e tente novamente.';
  }
  ngOnDestroy(): void { this.destroyed.next(); this.destroyed.complete(); }
}
