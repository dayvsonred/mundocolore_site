import { Component, OnDestroy, OnInit } from '@angular/core';
import { MatDialog } from '@angular/material/dialog';
import { Subject } from 'rxjs';
import { takeUntil } from 'rxjs/operators';
import { ExternalRegistration } from '../../../core/services/external-registration.model';
import { ExternalRegistrationsService } from '../../../core/services/external-registrations.service';
import { ExternalRegistrationLinkDialogComponent } from './external-registration-link-dialog.component';

@Component({ selector: 'app-external-registrations', templateUrl: './external-registrations.component.html', styleUrls: ['./external-registrations.scss'] })
export class ExternalRegistrationsComponent implements OnInit, OnDestroy {
  rows: ExternalRegistration[] = [];
  filters: Record<string, string> = { status: 'pending' };
  private appliedFilters: Record<string, string> = {};
  next = '';
  loading = false;
  error = '';
  message = '';
  readonly publicUrl = `${window.location.origin}/cadastro-cliente-externo`;
  private destroyed = new Subject<void>();
  constructor(private api: ExternalRegistrationsService, private dialog: MatDialog) {}
  ngOnInit(): void { this.load(); }
  load(more = false): void {
    if (this.loading) return;
    this.loading = true; this.error = '';
    if (!more) this.appliedFilters = { ...this.filters };
    this.api.list({ ...this.appliedFilters, cursor: more ? this.next : '' }).pipe(takeUntil(this.destroyed)).subscribe({
      next: result => { this.rows = more ? [...new Map([...this.rows, ...result.items].map(row => [row.id, row])).values()] : result.items; this.next = result.next_cursor; this.loading = false; },
      error: err => { this.loading = false; this.error = err?.error?.message || 'Não foi possível consultar os preenchimentos.'; }
    });
  }
  clear(): void { if (this.loading) return; this.filters = { status: 'pending' }; this.load(); }
  open(row: ExternalRegistration): void {
    this.dialog.open(ExternalRegistrationLinkDialogComponent, { width: '1080px', maxWidth: '96vw', data: { id: row.id } }).afterClosed()
      .pipe(takeUntil(this.destroyed)).subscribe((linked?: boolean) => { if (linked) { this.message = 'Preenchimento vinculado e dados cadastrais atualizados.'; this.load(); } });
  }
  ngOnDestroy(): void { this.destroyed.next(); this.destroyed.complete(); }
}
