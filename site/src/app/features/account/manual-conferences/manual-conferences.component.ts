import { Component, HostListener, Injectable, OnDestroy, OnInit } from '@angular/core';
import { CanDeactivate } from '@angular/router';
import { MatDialog } from '@angular/material/dialog';
import { Subject, defer, from } from 'rxjs';
import { concatMap, finalize, takeUntil, tap, toArray } from 'rxjs/operators';
import { ManualConferencesService } from '../../../core/services/manual-conferences.service';
import { ManualOrdersService, ManualPage, ManualRecord } from '../../../core/services/manual-orders.service';
import { ManualItemCreateDialogComponent } from '../manual-admin/manual-item-create-dialog.component';
import { conferenceWorkbook } from './manual-conference-export';
import { ConferenceExportScope, ConferenceFilters, ConferenceRow, ConferenceSaveRequest, ConferenceSort,
  automaticConferenceSale, conferenceExportRows, conferenceFilterError, conferenceMoney, conferenceMoneyText, conferenceRowKey,
  conferenceSaveRow, conferenceState, conferenceTotals, emptyConferenceFilters, filterConferenceRows } from './manual-conference.model';

@Component({ selector: 'app-manual-conferences', templateUrl: './manual-conferences.component.html', styleUrls: ['./manual-conferences.component.scss'] })
export class ManualConferencesComponent implements OnInit, OnDestroy {
  orders: ManualRecord[] = [];
  rows: ConferenceRow[] = [];
  filteredRows: ConferenceRow[] = [];
  filters = emptyConferenceFilters();
  private appliedFilters = emptyConferenceFilters();
  totals = conferenceTotals([]);
  selected = new Set<string>();
  changed = new Set<string>();
  invalid = new Set<string>();
  revisions: Record<string, number> = {};
  page = 0;
  readonly pageSize = 100;
  sort: ConferenceSort = 'client_name';
  descending = false;
  loading = false;
  saving = false;
  exporting = false;
  ready = false;
  stale = false;
  sheetMode = false;
  progress = '';
  error = '';
  filterError = '';
  message = '';
  reason = '';
  exportScope: ConferenceExportScope = 'filtered';
  copyFallback = '';
  addOpen = false;
  addOrderId = '';
  customerQuery = '';
  customers: ManualRecord[] = [];
  customerId = '';
  customerLoading = false;
  addError = '';
  readonly letters = ['A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N'];
  private baseline = new Map<string, ConferenceRow>();
  private destroyed = new Subject<void>();

  constructor(private api: ManualConferencesService, private manualApi: ManualOrdersService, private dialog: MatDialog) {}

  ngOnInit(): void { this.load(); }
  get busy(): boolean { return this.loading || this.saving; }
  get pageRows(): ConferenceRow[] { return this.filteredRows.slice(this.page * this.pageSize, (this.page + 1) * this.pageSize); }
  get pageCount(): number { return Math.max(1, Math.ceil(this.filteredRows.length / this.pageSize)); }
  get pendingRows(): ConferenceRow[] {
    const filtered = new Set(this.filteredRows.map(conferenceRowKey));
    return this.rows.filter(row => this.changed.has(conferenceRowKey(row)) || (!row.snapshot_saved && filtered.has(conferenceRowKey(row))));
  }
  get allSelected(): boolean { return !!this.filteredRows.length && this.filteredRows.every(row => this.selected.has(conferenceRowKey(row))); }
  get someSelected(): boolean { return !this.allSelected && this.filteredRows.some(row => this.selected.has(conferenceRowKey(row))); }
  get exportRows(): ConferenceRow[] {
    return this.exportScope === 'all' ? this.rows : this.exportScope === 'selected' ? this.rows.filter(row => this.selected.has(conferenceRowKey(row))) : this.filteredRows;
  }
  get canExport(): boolean { return this.ready && !this.busy && !this.exporting && !this.invalid.size && !this.filterError && !!this.exportRows.length && conferenceTotals(this.exportRows).valid; }
  get canSave(): boolean { return this.ready && !this.busy && !this.stale && !this.invalid.size && !!this.pendingRows.length && !!this.reason.trim(); }
  trackRow(_index: number, row: ConferenceRow): string { return conferenceRowKey(row); }
  key(row: ConferenceRow): string { return conferenceRowKey(row); }

  load(successMessage = ''): void {
    if (this.busy || (this.changed.size && !window.confirm('Descartar as alterações não salvas e recarregar os pedidos?'))) return;
    this.loading = true; this.ready = false; this.error = ''; this.message = ''; this.progress = 'Carregando a lista de pedidos…';
    const rows: ConferenceRow[] = [], revisions: Record<string, number> = {};
    let completed = 0, count = 0;
    this.api.orders().pipe(
      tap(orders => { this.orders = orders; count = orders.length; }),
      concatMap(orders => from(orders)),
      concatMap(order => this.api.conference(order.id, loaded => this.progress = `Consultando ${order.name}: ${loaded} peças · pedido ${completed + 1} de ${count}`).pipe(
        tap(result => { rows.push(...result.rows); revisions[order.id] = result.revision; completed++; })
      )), toArray(), takeUntil(this.destroyed), finalize(() => this.loading = false)
    ).subscribe({
      next: () => {
        this.rows = rows; this.revisions = revisions; this.baseline.clear();
        rows.forEach(row => this.baseline.set(conferenceRowKey(row), { ...row }));
        this.changed.clear(); this.invalid.clear(); this.selected.clear(); this.stale = false; this.ready = true;
        this.applyFilters(); this.progress = ''; this.message = successMessage;
      },
      error: error => { this.error = error?.error?.message || 'Não foi possível consultar todos os pedidos. Recarregue para obter os totais completos.'; }
    });
  }

  applyFilters(): void {
    this.filterError = conferenceFilterError(this.filters);
    if (this.filterError) return;
    this.appliedFilters = { ...this.filters }; this.page = 0; this.refresh();
  }
  clearFilters(): void { this.filters = { ...emptyConferenceFilters(), checked: '' }; this.applyFilters(); }
  refresh(): void {
    this.filteredRows = filterConferenceRows(this.rows, this.appliedFilters).sort((a, b) => {
      const left = this.sort === 'profit' ? a.sale_price_cents - a.cost_price_cents : a[this.sort];
      const right = this.sort === 'profit' ? b.sale_price_cents - b.cost_price_cents : b[this.sort];
      const comparison = typeof left === 'number' && typeof right === 'number' ? left - right : String(left).localeCompare(String(right), 'pt-BR', { numeric: true });
      return (this.descending ? -comparison : comparison) || conferenceRowKey(a).localeCompare(conferenceRowKey(b));
    });
    this.page = Math.min(this.page, this.pageCount - 1); this.recalculate();
  }
  recalculate(): void { this.totals = conferenceTotals(this.filteredRows); }
  selectAll(checked: boolean): void { this.filteredRows.forEach(row => checked ? this.selected.add(this.key(row)) : this.selected.delete(this.key(row))); }
  select(row: ConferenceRow, checked: boolean): void { checked ? this.selected.add(this.key(row)) : this.selected.delete(this.key(row)); }

  touch(row: ConferenceRow): void {
    const key = this.key(row), before = this.baseline.get(key);
    if (before && conferenceState(row) === conferenceState(before) && row.costText === before.costText && row.saleText === before.saleText) this.changed.delete(key);
    else this.changed.add(key);
    if (conferenceMoney(row.costText, 100000000000) === undefined || conferenceMoney(row.saleText) === undefined || (row.note || '').length > 500 || /[\u0000-\u001f\u007f]/.test(row.note || '')) this.invalid.add(key);
    else this.invalid.delete(key);
    this.message = ''; this.recalculate();
  }
  moneyError(row: ConferenceRow, field: 'cost' | 'sale'): boolean { return conferenceMoney(field === 'cost' ? row.costText : row.saleText, field === 'cost' ? 100000000000 : undefined) === undefined; }
  editMoney(row: ConferenceRow, field: 'cost' | 'sale', text: string): void {
    if (this.busy || this.stale || row.reservation_id) return;
    const cents = conferenceMoney(text, field === 'cost' ? 100000000000 : undefined);
    if (field === 'cost') {
      row.costText = text;
      if (cents !== undefined) {
        row.cost_price_cents = cents; row.manual_cost = true;
        if (!row.manual_sale) { row.sale_price_cents = automaticConferenceSale(row); row.saleText = conferenceMoneyText(row.sale_price_cents); }
      }
    } else {
      row.saleText = text;
      if (cents !== undefined) { row.sale_price_cents = cents; row.manual_sale = true; }
    }
    this.touch(row);
  }
  finishMoney(row: ConferenceRow, field: 'cost' | 'sale'): void {
    if (this.moneyError(row, field)) return;
    if (field === 'cost') row.costText = conferenceMoneyText(row.cost_price_cents); else row.saleText = conferenceMoneyText(row.sale_price_cents);
    this.touch(row); this.refresh();
  }
  restoreAutomatic(row: ConferenceRow): void {
    if (this.busy || this.stale || row.reservation_id) return;
    row.manual_cost = false; row.manual_sale = false; row.cost_price_cents = row.system_cost_price_cents;
    row.sale_price_cents = automaticConferenceSale(row);
    row.costText = conferenceMoneyText(row.cost_price_cents); row.saleText = conferenceMoneyText(row.sale_price_cents);
    this.touch(row); this.refresh();
  }
  cancel(): void {
    if (this.busy) return;
    this.rows = this.rows.map(row => ({ ...(this.baseline.get(this.key(row)) || row) }));
    this.changed.clear(); this.invalid.clear(); this.error = ''; this.message = 'Alterações locais descartadas.'; this.refresh();
  }

  save(): void {
    if (!this.canSave) return;
    const batches: { orderId: string; rows: ConferenceRow[] }[] = [];
    const groups = new Map<string, ConferenceRow[]>();
    this.pendingRows.forEach(row => { if (!groups.has(row.order_id)) groups.set(row.order_id, []); groups.get(row.order_id)!.push(row); });
    groups.forEach((rows, orderId) => { for (let start = 0; start < rows.length; start += 40) batches.push({ orderId, rows: rows.slice(start, start + 40) }); });
    this.saving = true; this.error = ''; this.message = '';
    let saved = 0;
    from(batches).pipe(concatMap((batch, index) => defer(() => {
      this.progress = `Salvando lote ${index + 1} de ${batches.length}…`;
      const body: ConferenceSaveRequest = { expected_revision: this.revisions[batch.orderId] || 0, request_id: crypto.randomUUID(), reason: this.reason.trim(), rows: batch.rows.map(conferenceSaveRow) };
      return this.api.save(batch.orderId, body).pipe(tap(result => {
        this.revisions[batch.orderId] = result.revision;
        batch.rows.forEach(row => {
          row.revision = result.item_revisions[row.id]; row.snapshot_saved = true; row.saved_at = result.saved_at;
          row.system_sale_price_cents = automaticConferenceSale(row);
          this.baseline.set(this.key(row), { ...row }); this.changed.delete(this.key(row));
        });
        saved += result.saved_count;
      }));
    })), toArray(), takeUntil(this.destroyed), finalize(() => { this.saving = false; this.progress = ''; })).subscribe({
      next: () => { this.message = `Conferência salva: ${saved} peça(s). Os valores também foram atualizados nos pedidos manuais.`; this.refresh(); },
      error: error => {
        this.stale = error?.status === 409;
        this.error = `${saved ? `${saved} peça(s) já foram salvas. ` : ''}${error?.error?.message || 'Não foi possível concluir o salvamento. Tente novamente; se o problema persistir, recarregue os dados.'} As demais alterações continuam na tela.`;
      }
    });
  }

  pasteMoney(event: ClipboardEvent, rowIndex: number, field: 'cost' | 'sale'): void {
    const text = event.clipboardData?.getData('text/plain') || '';
    if (!/[\t\r\n]/.test(text)) return;
    event.preventDefault();
    if (this.busy || this.stale) return;
    const lines = text.replace(/\r\n/g, '\n').replace(/\r/g, '\n').replace(/\n$/, '').split('\n');
    const changes: { row: ConferenceRow; cost?: string; sale?: string }[] = [];
    for (let index = 0; index < lines.length; index++) {
      const row = this.filteredRows[rowIndex + index], values = lines[index].split('\t');
      if (!row || row.reservation_id || values.length > (field === 'cost' ? 2 : 1) || values.some((value, column) => conferenceMoney(value, field === 'cost' && column === 0 ? 100000000000 : undefined) === undefined)) {
        this.error = 'A colagem não foi aplicada. Cole apenas custo e venda, sem cabeçalhos, com valores válidos e linhas sem impressão pendente.'; return;
      }
      changes.push({ row, ...(field === 'cost' ? { cost: values[0], sale: values[1] } : { sale: values[0] }) });
    }
    changes.forEach(change => {
      if (change.cost !== undefined) this.editMoney(change.row, 'cost', change.cost);
      if (change.sale !== undefined) this.editMoney(change.row, 'sale', change.sale);
    });
    this.error = ''; this.message = `${changes.length} linha(s) colada(s). Salve para atualizar os pedidos.`; this.recalculate();
  }

  async exportExcel(): Promise<void> {
    if (!this.canExport) return;
    const rows = this.exportRows.map(row => ({ ...row })), draft = !!this.changed.size;
    const scope = this.exportScope, filters = { ...this.appliedFilters };
    this.exporting = true; this.error = '';
    try {
      const XLSX = await import('xlsx');
      const book = conferenceWorkbook(XLSX, rows, scope, draft, filters);
      const date = new Date().toLocaleDateString('sv-SE', { timeZone: 'America/Sao_Paulo' });
      XLSX.writeFile(book, `conferencia-manual-${date}.xlsx`);
    } catch { this.error = 'Não foi possível gerar o Excel. Tente novamente.'; }
    finally { this.exporting = false; }
  }
  async copy(): Promise<void> {
    if (!this.canExport) return;
    const text = conferenceExportRows(this.exportRows).map(row => row.map((value, column) => {
      if (typeof value === 'number') return column >= 7 && column <= 9 ? value.toFixed(2).replace('.', ',') : String(value);
      const safe = value.replace(/[\t\r\n\u0000]/g, ' '); return /^[\s\u0000-\u001f]*[=+\-@]/.test(safe) ? "'" + safe : safe;
    }).join('\t')).join('\r\n');
    this.copyFallback = '';
    try { await navigator.clipboard.writeText(text); this.message = 'Tabela e totais copiados. Cole no Excel com Ctrl + V.'; }
    catch { this.copyFallback = text; this.message = 'Selecione o texto abaixo e copie com Ctrl + C.'; }
  }

  openAdd(): void {
    if (this.busy || this.changed.size) return;
    this.addOpen = !this.addOpen; this.addError = ''; this.addOrderId = this.filters.order || this.orders[0]?.id || '';
    this.customers = [...new Map(this.rows.map(row => [row.client_id, { id: row.client_id, name: row.client_name } as ManualRecord])).values()].sort((a, b) => a.name.localeCompare(b.name, 'pt-BR'));
    this.customerId = ''; this.customerQuery = '';
  }
  searchCustomers(): void {
    if (this.customerLoading) return;
    this.customerLoading = true; this.addError = ''; this.customerId = '';
    this.manualApi.request<ManualPage>('GET', '/customers-manual', undefined, { q: this.customerQuery.trim(), limit: '100' }).pipe(
      takeUntil(this.destroyed), finalize(() => this.customerLoading = false)
    ).subscribe({ next: result => { this.customers = result.items; if (result.next_cursor) this.addError = 'Há mais clientes. Refine a busca por nome ou telefone.'; }, error: error => this.addError = error?.error?.message || 'Não foi possível consultar os clientes.' });
  }
  addItem(): void {
    const client = this.customers.find(customer => customer.id === this.customerId);
    if (this.busy || this.changed.size || !client || !this.addOrderId) return;
    this.dialog.open(ManualItemCreateDialogComponent, { width: '800px', maxWidth: '96vw', data: { client, orderId: this.addOrderId } }).afterClosed()
      .pipe(takeUntil(this.destroyed)).subscribe(result => {
        if (result?.saved) {
          this.addOpen = false; this.filters = { ...emptyConferenceFilters(), checked: '' };
          this.load('Item adicionado ao pedido. Os filtros foram limpos para incluir as novas peças não bipadas.');
        }
      });
  }

  canLeave(): boolean { return !this.saving && (!this.changed.size || window.confirm('Sair e descartar as alterações não salvas da conferência?')); }
  @HostListener('window:beforeunload', ['$event']) beforeUnload(event: BeforeUnloadEvent): void {
    if (this.changed.size || this.saving) { event.preventDefault(); event.returnValue = ''; }
  }
  ngOnDestroy(): void { this.destroyed.next(); this.destroyed.complete(); }
}

@Injectable({ providedIn: 'root' })
export class ManualConferencesLeaveGuard implements CanDeactivate<ManualConferencesComponent> {
  canDeactivate(component: ManualConferencesComponent): boolean { return component.canLeave(); }
}
