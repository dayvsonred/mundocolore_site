import { Component, OnDestroy, OnInit } from '@angular/core';
import { MatDialog } from '@angular/material/dialog';
import { ActivatedRoute } from '@angular/router';
import { forkJoin, from, Observable, of, Subject, throwError } from 'rxjs';
import { catchError, concatMap, finalize, map, takeUntil, tap, toArray } from 'rxjs/operators';
import { ImportPreview, ManualOrdersService, ManualPage, ManualRecord } from '../../../core/services/manual-orders.service';
import { ManualOrderExportDataService, ManualExportScope } from '../../../core/services/manual-order-export-data.service';
import { spreadsheetRowCount, WebSpreadsheetData } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';
import { manualWebSpreadsheet } from './manual-web-spreadsheet';
import { manualPaymentWebSpreadsheet } from './manual-payment-web-spreadsheet';
import { ProductBrandRecord, ProductCollectionRecord, ProductService } from '../../../core/services/product.service';
import { ManualItemDialogResult, ManualItemEditDialogComponent } from './manual-item-edit-dialog.component';
import { combineManualOrders, exportManualOrder, ManualExportFormat, ManualPdfLayout } from './manual-order-export';
import { displayDueDate, previewDueDates } from './installment-schedule';
import { CustomerMergeDialogComponent, CustomerMergeDialogResult } from './customer-merge-dialog.component';
import { ManualItemCreateDialogComponent } from './manual-item-create-dialog.component';
import { ManualOrderCompleteService } from '../../../core/services/manual-order-complete.service';
import { CompleteOrderLayout, exportCompleteOrder } from './manual-complete-order-export';

interface OrderItemFilters {
  client: string; code: string; color: string; size: string; checked: string; invoice_status: string; invoice_q: string;
  cost_min: number | null; cost_max: number | null; sale_min: number | null; sale_max: number | null;
}
const emptyItemFilters = (): OrderItemFilters => ({
  client: '', code: '', color: '', size: '', checked: '', invoice_status: '', invoice_q: '',
  cost_min: null, cost_max: null, sale_min: null, sale_max: null
});

@Component({
  selector: 'app-manual-admin', templateUrl: './manual-admin.component.html', styleUrls: ['./manual-admin.component.scss']
})
export class ManualAdminComponent implements OnInit, OnDestroy {
  view = 'orders-manual';
  rows: ManualRecord[] = [];
  private selectedCustomers = new Map<string, ManualRecord>();
  brands: ProductBrandRecord[] = [];
  collections: ProductCollectionRecord[] = [];
  filters: Record<string, string> = { brand: '', collection_key: '', q: '', status: '' };
  private appliedListFilters: Record<string, string> = {};
  private listRequestId = 0;
  next = '';
  loading = false;
  private pendingRequests = 0;
  message = '';
  error = '';
  orderName = '';
  selectedOrder?: ManualRecord;
  selectedInvoice?: ManualRecord;
  spreadInvoice?: ManualRecord;
  invoiceSpread: number | null = 0;
  invoiceInstallments: Record<string, number | null> = {};
  clientInstallments: Record<string, number | null> = {};
  customer?: ManualRecord;
  orderDates?: ManualRecord;
  orderDateClients: { id: string; name: string; revision: number }[] = [];
  orderDateStart = '';
  orderDateFixed = false;
  orderDateApplyAll = false;
  private orderDatesRequestId = 0;
  detailItems: ManualRecord[] = [];
  history: ManualRecord[] = [];
  detailNext = '';
  completeExportLayout: CompleteOrderLayout = 'normal';
  completeExportBusy = false;
  completeExportProgress = '';
  private completeExportCancelled = new Subject<void>();
  private completeExportId = 0;
  itemFilters = emptyItemFilters();
  private appliedItemFilters: Record<string, string> = {};
  orderSizes: string[] = [];
  private detailOrderId = '';
  private detailRequestId = 0;
  private optionsRequestId = 0;
  private destroyed = new Subject<void>();
  clientItems: ManualRecord[] = [];
  clientNext = '';
  clientFilters: Record<string, string> = { order_id: '', code: '', color: '', size: '', checked: '', use_csv_price: '' };
  private appliedClientFilters: Record<string, string> = {};
  clientOrderOptions: ManualRecord[] = [];
  private clientRequestId = 0;
  private customerRequestId = 0;
  pricingDrafts: Record<string, { item: ManualRecord; value: boolean }> = {};
  bulkPricingChoice?: boolean;
  exportFormat: ManualExportFormat = 'pdf';
  exportPdfLayout: ManualPdfLayout = 'normal';
  get isWebExport(): boolean { return this.exportFormat === 'WEB_SPREADSHEET' || this.exportFormat === 'WEB_SPREADSHEET_PAYMENT'; }
  exportScope: ManualExportScope = 'all';
  webSpreadsheet?: WebSpreadsheetData;
  exporting = false;
  private exportRequestId = 0;
  private exportCancelled = new Subject<void>();
  private exportSelection = new Map<string, { id: string; order_id: string }>();
  private bulkExportChoice?: boolean;
  ean = '';
  lookup?: { products: ManualRecord[]; clients: { client: ManualRecord; items: ManualRecord[]; quantity: number }[] };
  uploadKind = '';
  file?: File;
  preview?: ImportPreview;
  fileBody?: Record<string, unknown>;
  resolutions: Record<string, string> = {};
  intentional = false;
  documentURL = '';
  fieldDictionary: Record<string, string> = {};
  readonly customerFields = [
    ['name', 'Nome'], ['phone', 'Telefone / WhatsApp'], ['email', 'E-mail'], ['cpf', 'CPF'], ['postal_code', 'CEP'],
    ['street', 'Logradouro'], ['number', 'Número'], ['complement', 'Complemento'], ['neighborhood', 'Bairro'],
    ['city', 'Cidade'], ['state', 'UF'], ['referral_name', 'Indicação'], ['notes', 'Observações']
  ];

  constructor(private api: ManualOrdersService, private products: ProductService, private route: ActivatedRoute, private dialog: MatDialog,
    private exportData: ManualOrderExportDataService, private completeOrders: ManualOrderCompleteService) {}
  ngOnInit(): void {
    this.route.data.pipe(takeUntil(this.destroyed)).subscribe(data => {
      this.view = String(data['view'] || 'orders-manual');
      this.selectedCustomers.clear();
      this.closeOrder(); this.selectedInvoice = undefined; this.closeCustomer();
      this.spreadInvoice = undefined;
      this.closeOrderDates();
      this.filters = { brand: '', collection_key: '', q: '', status: '' }; this.load();
    });
    forkJoin({ brands: this.products.getBrands(), collections: this.products.getCollections() }).pipe(takeUntil(this.destroyed)).subscribe({
      next: options => { this.brands = options.brands; this.collections = options.collections; },
      error: e => this.fail(e)
    });
  }
  get title(): string { return this.view === 'customers-manual' ? 'Clientes manuais' : this.view === 'danfe' ? 'Notas DANFE' : 'Pedidos manuais'; }
  get selectedCustomerCount(): number { return this.selectedCustomers.size; }
  isCustomerSelected(client: ManualRecord): boolean { return this.selectedCustomers.has(client.id); }
  get allLoadedCustomersSelected(): boolean {
    const available = this.rows.filter(client => !client['merge_operation_id']);
    return available.length > 0 && available.every(client => this.isCustomerSelected(client));
  }
  get customerSelectionIndeterminate(): boolean { return !this.allLoadedCustomersSelected && this.rows.some(client => this.isCustomerSelected(client)); }
  toggleCustomer(client: ManualRecord, checked: boolean): void {
    if (this.loading || client['merge_operation_id']) return;
    if (checked) this.selectedCustomers.set(client.id, { ...client }); else this.selectedCustomers.delete(client.id);
  }
  toggleLoadedCustomers(checked: boolean): void { this.rows.forEach(client => this.toggleCustomer(client, checked)); }
  clearCustomerSelection(): void { this.selectedCustomers.clear(); }
  mergeCustomers(operationId?: string): void {
    if (this.loading || this.pricingDraftCount || (!operationId && (this.selectedCustomerCount < 2 || this.selectedCustomerCount > 20))) return;
    this.dialog.open(CustomerMergeDialogComponent, { width: '760px', maxWidth: '95vw', data: { clients: [...this.selectedCustomers.values()], operationId } })
      .afterClosed().pipe(takeUntil(this.destroyed)).subscribe((result?: CustomerMergeDialogResult) => {
        if (!result?.refresh) return;
        this.clearCustomerSelection(); this.webSpreadsheet = undefined; this.clearExportSelection(); this.load();
        if (result.completed && result.targetId) { this.message = 'Pedidos unificados. Os itens e o histórico foram preservados.'; this.openCustomer(result.targetId); }
        else if (this.customer) this.closeCustomer();
      });
  }
  addCustomerItem(): void {
    if (this.loading || this.pricingDraftCount || this.selectedCustomerCount !== 1) return;
    const client = [...this.selectedCustomers.values()][0];
    this.dialog.open(ManualItemCreateDialogComponent, { width: '760px', maxWidth: '95vw', data: { client, orderId: this.customer?.id === client.id ? this.clientFilters['order_id'] : '' } })
      .afterClosed().pipe(takeUntil(this.destroyed)).subscribe((result?: { saved: boolean }) => {
        if (!result?.saved) return;
        this.message = 'Item incluído no pedido da cliente.'; this.webSpreadsheet = undefined; this.load();
        if (this.customer?.id === client.id) { this.loadClientOrders(); this.loadClientOrderOptions(client.id); }
      });
  }
  get filteredCollections(): ProductCollectionRecord[] { return this.collections.filter(c => !this.filters['brand'] || (c.brand_key || c.brand) === this.filters['brand']); }
  get candidateNames(): string[] { return Object.keys(this.preview?.client_candidates || {}).filter(k => (this.preview?.client_candidates?.[k] || []).length > 0); }
  get customerOrders(): ManualRecord[] {
    return this.clientOrderOptions.length ? this.clientOrderOptions : [...new Map(this.clientItems.map(item => [item.order_id, item])).values()];
  }
  private validInstallments(value: number | null | undefined): boolean {
    if (value == null || !Number.isInteger(value) || value < 1 || value > 360) {
      this.error = 'Parcelamento deve ser um inteiro entre 1 e 360.'; return false;
    }
    return true;
  }
  saveInvoiceInstallments(invoice: ManualRecord): void {
    const count = this.invoiceInstallments[invoice.key];
    if (!this.validInstallments(count)) return;
    this.run(this.api.request<ManualRecord>('PATCH', `/danfe/${encodeURIComponent(invoice.key)}/installments`, { installments: count }),
      updated => {
        this.rows = this.rows.map(row => row.key === invoice.key ? updated : row);
        if (this.selectedInvoice?.key === invoice.key) this.selectedInvoice = updated;
        this.message = 'Parcelamento padrão da nota atualizado. Configurações específicas de cliente/pedido são preservadas.';
      });
  }
  saveClientInstallments(order: ManualRecord): void {
    if (!this.customer?.id) return;
    const count = this.clientInstallments[order.order_id];
    if (!this.validInstallments(count)) return;
    this.run(this.api.request('PATCH', `/orders-manual/${encodeURIComponent(order.order_id)}/clients/${encodeURIComponent(this.customer.id)}/receipt-settings`, { installments: count }),
      () => { this.message = 'Parcelamento atualizado para este cliente e pedido.'; this.loadClientOrders(); });
  }
  datePreview(start = '', fixed = false): string {
    return previewDueDates(start,fixed).map((date,index)=>`${index+1}ª ${displayDueDate(date)}`).join(' · ');
  }
  private validDate(start: string, fixed: boolean): boolean {
    if ((!start && fixed) || (start && !previewDueDates(start,fixed).length)) {
      this.error = 'Informe uma data início parcelamento válida. Vencimento dia fixo exige uma data.'; return false;
    }
    return true;
  }
  scheduleDescription(order: ManualRecord): string {
    const source: Record<string,string> = { client_order: 'Ajuste deste cliente/pedido', customer: 'Data do cliente', order: 'Padrão do grupo', none: 'Sem data definida' };
    return order.installment_start_date ? `${source[order.schedule_source || 'none']} — ${displayDueDate(order.installment_start_date)} · ${order.fixed_due_day ? 'dia fixo mensal' : 'a cada 30 dias'}` : 'Sem data definida';
  }
  useInheritedDates(order: ManualRecord): void {
    if (!this.customer?.id) return;
    const id = this.customer.id;
    this.run(this.api.request('PATCH',`/orders-manual/${encodeURIComponent(order.order_id)}/clients/${encodeURIComponent(id)}/receipt-settings`,
      { inherit_dates: true, expected_revision: order.receipt_settings_revision || 0 }), () => {
        this.message = 'O pedido voltou a usar a data do cliente ou o padrão do grupo.'; this.loadClientOrderOptions(id);
      });
  }
  editOrderDates(order: ManualRecord): void {
    const requestId = ++this.orderDatesRequestId;
    this.orderDates = undefined;
    this.run(this.api.request<{ order: ManualRecord; clients: { id:string; name:string; revision:number }[] }>('GET',`/orders-manual/${encodeURIComponent(order.id)}/installment-dates`), result => {
      this.orderDates = result.order; this.orderDateClients = result.clients;
      this.orderDateStart = result.order.installment_start_date || ''; this.orderDateFixed = !!result.order.fixed_due_day; this.orderDateApplyAll = false;
    },()=>requestId===this.orderDatesRequestId);
  }
  closeOrderDates(): void { this.orderDatesRequestId++; this.orderDates = undefined; this.orderDateClients = []; }
  saveOrderDates(): void {
    if (!this.orderDates || this.loading || !this.validDate(this.orderDateStart,this.orderDateFixed)) return;
    if (this.orderDateApplyAll && !this.orderDateStart) { this.error = 'Defina uma data para aplicar aos clientes existentes.'; return; }
    const selected = this.orderDates, clients = [...this.orderDateClients], applyAll = this.orderDateApplyAll;
    let savedDefault = false, updatedClients = 0;
    this.run(this.api.request<ManualRecord>('PATCH',`/orders-manual/${encodeURIComponent(selected.id)}/installment-dates`, {
      installment_start_date: this.orderDateStart, fixed_due_day: this.orderDateFixed, expected_revision: selected.revision || 0
    }).pipe(concatMap(order => {
      savedDefault = true; this.rows = this.rows.map(row=>row.id===order.id?order:row); this.orderDates = order;
      if (!applyAll || !clients.length) return of(order);
      const batches = []; for (let index=0;index<clients.length;index+=90) batches.push(clients.slice(index,index+90));
      return from(batches).pipe(concatMap(batch=>this.api.request('POST',`/orders-manual/${encodeURIComponent(order.id)}/installment-dates`, {
        schedule_revision: order.schedule_revision, clients: batch.map(client=>({ id:client.id, expected_revision:client.revision }))
      }).pipe(tap(()=>updatedClients+=batch.length))),toArray(),map(()=>order));
    }),catchError(error=>{
      if (savedDefault) { this.message = `Padrão do grupo salvo; ${updatedClients} cliente(s) atualizados. Reabra a configuração para consultar os restantes antes de tentar novamente.`; this.closeOrderDates(); }
      return throwError(()=>error);
    })),()=>{
      this.message = applyAll ? `Datas aplicadas a ${updatedClients} cliente(s) deste grupo. Atualize os documentos abertos no app de etiquetas.` : 'Padrão de datas salvo para este grupo. Configurações individuais são preservadas.';
      this.closeOrderDates(); if (this.customer?.id) this.loadClientOrderOptions(this.customer.id);
    });
  }
  private loadClientOrderOptions(id: string): void {
    const generation = this.customerRequestId;
    this.run(this.api.request<{ orders:ManualRecord[] }>('GET',`/orders-manual/clients/${encodeURIComponent(id)}/order-options`),options=>{
      this.clientOrderOptions = options.orders || [];
      this.clientOrderOptions.forEach(order=>this.clientInstallments[order.order_id]=order.installments || 3);
    },()=>id===this.customer?.id && generation===this.customerRequestId);
  }
  candidates(name: string): ManualRecord[] { return this.preview?.client_candidates?.[name] || []; }
  get ready(): boolean {
    return !!this.preview && !this.preview.already_imported && !(this.preview.preview?.errors.length) &&
      this.candidateNames.every(name => !!this.resolutions[name]);
  }
  run<T>(work: Observable<T>, done: (value: T) => void, current: () => boolean = () => true): void {
    this.pendingRequests++; this.loading = true; this.error = '';
    work.pipe(takeUntil(this.destroyed), finalize(() => { this.pendingRequests--; this.loading = this.pendingRequests > 0; })).subscribe({
      next: value => { if (current()) done(value); }, error: e => { if (current()) this.fail(e); }
    });
  }
  fail(e: any): void { this.error = e?.error?.message || e?.message || 'Não foi possível concluir a operação.'; }
  load(more = false): void {
    if (!more) this.appliedListFilters = Object.fromEntries(Object.entries(this.filters).map(([key, value]) => [key, value.trim()]));
    const requestId = ++this.listRequestId;
    this.run(this.api.request<ManualPage>('GET', `/${this.view}`, undefined, { ...this.appliedListFilters, cursor: more ? this.next : '' }),
      page => {
        this.rows = more ? [...this.rows, ...page.items] : page.items; this.next = page.next_cursor;
        if (this.view === 'danfe') page.items.forEach(row => this.invoiceInstallments[row.key] = row.installments || 3);
      }, () => requestId === this.listRequestId);
  }
  clearListFilters(): void { this.filters = { brand: '', collection_key: '', q: '', status: '' }; this.load(); }
  createOrder(): void {
    if (!this.orderName.trim() || !this.filters['collection_key']) { this.error = 'Preencha o nome do pedido e selecione a coleção.'; return; }
    this.run(this.api.request<ManualRecord>('POST', '/orders-manual', { name: this.orderName, collection_key: this.filters['collection_key'] }),
      order => { this.orderName = ''; this.selectedOrder = order; this.detailItems = []; this.history = []; this.detailNext = ''; this.message = 'Pedido criado. Agora importe o CSV.'; this.load(); });
  }
  openOrder(row: ManualRecord, more = false): void {
    const switched = this.detailOrderId !== row.id;
    if (switched) {
      this.cancelCompleteExport();
      this.preview = undefined; this.fileBody = undefined; this.file = undefined;
      this.itemFilters = emptyItemFilters(); this.appliedItemFilters = {}; this.orderSizes = [];
      this.detailOrderId = row.id;
    }
    if (!more || switched) { this.detailItems = []; this.detailNext = ''; }
    const requestId = ++this.detailRequestId;
    this.selectedInvoice = undefined;
    this.selectedOrder = row;
    this.run(this.api.request<ManualPage>('GET', `/orders-manual/${encodeURIComponent(row.id)}`, undefined, { ...this.appliedItemFilters, cursor: more && !switched ? this.detailNext : '' }),
      page => {
        if (requestId !== this.detailRequestId) return;
        this.selectedOrder = page.record; this.detailItems = more && !switched ? [...this.detailItems, ...page.items] : page.items;
        this.detailNext = page.next_cursor; this.history = page.imports || [];
      }, () => requestId === this.detailRequestId);
    if (switched) this.loadOrderSizes(row.id);
  }
  closeOrder(): void {
    this.cancelCompleteExport();
    this.detailRequestId++; this.optionsRequestId++;
    this.detailOrderId = ''; this.selectedOrder = undefined; this.detailItems = []; this.detailNext = ''; this.history = [];
    this.preview = undefined; this.fileBody = undefined; this.file = undefined;
    this.itemFilters = emptyItemFilters(); this.appliedItemFilters = {}; this.orderSizes = [];
  }
  private cancelCompleteExport(): void {
    this.completeExportId++; this.completeExportCancelled.next(); this.completeExportBusy = false; this.completeExportProgress = '';
  }
  exportWholeOrder(format: 'xls' | 'csv'): void {
    if (!this.selectedOrder || this.completeExportBusy) return;
    const id = this.selectedOrder.id, layout = this.completeExportLayout, request = ++this.completeExportId;
    const active = () => request === this.completeExportId && id === this.selectedOrder?.id;
    this.completeExportBusy = true; this.error = ''; this.message = '';
    this.completeOrders.load(id, layout === 'payment', text => { if (active()) this.completeExportProgress = text; }).pipe(
      concatMap(order => from(exportCompleteOrder(order, layout, format, active))),
      takeUntil(this.completeExportCancelled), takeUntil(this.destroyed),
      finalize(() => { if (active()) { this.completeExportBusy = false; this.completeExportProgress = ''; } })
    ).subscribe({ next: () => { if (active()) this.message = 'Pedido completo exportado, incluindo todas as clientes e itens.'; }, error: e => { if (active()) this.fail(e); } });
  }
  loadOrderSizes(id: string): void {
    const requestId = ++this.optionsRequestId;
    this.run(this.api.request<{ sizes: string[] }>('GET', `/orders-manual/${encodeURIComponent(id)}/item-options`),
      result => {
        this.orderSizes = result.sizes || [];
        if (this.itemFilters.size && !this.orderSizes.includes(this.itemFilters.size)) this.orderSizes = [...this.orderSizes, this.itemFilters.size];
      }, () => this.detailOrderId === id && requestId === this.optionsRequestId);
  }
  applyItemFilters(): void {
    if (!this.selectedOrder) return;
    const values: Record<string, string> = {};
    for (const key of ['client', 'code', 'color', 'size', 'checked', 'invoice_status', 'invoice_q'] as const) {
      if (this.itemFilters[key].trim()) values[key] = this.itemFilters[key].trim();
    }
    for (const key of ['cost_min', 'cost_max', 'sale_min', 'sale_max'] as const) {
      const value = this.itemFilters[key];
      if (value == null) continue;
      if (!Number.isFinite(value) || value < 0 || value > 101000000000 || Math.abs(value * 100 - Math.round(value * 100)) > .001) {
        this.error = 'Informe preços positivos ou zero, com até duas casas decimais.'; return;
      }
      values[`${key}_cents`] = String(Math.round(value * 100));
    }
    for (const prefix of ['cost', 'sale'] as const) {
      const min = this.itemFilters[`${prefix}_min`], max = this.itemFilters[`${prefix}_max`];
      if (min != null && max != null && min > max) { this.error = 'O preço mínimo não pode ser maior que o máximo.'; return; }
    }
    this.appliedItemFilters = values;
    this.openOrder(this.selectedOrder);
  }
  clearItemFilters(): void { this.itemFilters = emptyItemFilters(); this.applyItemFilters(); }
  get hasItemFilters(): boolean { return Object.keys(this.appliedItemFilters).length > 0; }
  editItem(item: ManualRecord): void {
    if (!this.selectedOrder || this.loading || item.bipado || item.reservation_id || item.edit_blocked_reason) return;
    const order = this.selectedOrder;
    this.dialog.open(ManualItemEditDialogComponent, {
      width: '760px', maxWidth: '95vw', maxHeight: '92vh', ariaLabel: 'Editar item do pedido',
      data: { order: { ...order }, item: { ...item } }
    }).afterClosed().pipe(takeUntil(this.destroyed)).subscribe((result: ManualItemDialogResult | undefined) => {
      if (!result || this.selectedOrder?.id !== order.id) return;
      if (result.saved || result.refresh) {
        this.lookup = undefined;
        if (result.saved) this.message = 'Item atualizado. Os filtros foram mantidos; ele pode deixar de aparecer se não corresponder à busca. Faça uma nova busca antes de imprimir.';
        this.openOrder(this.selectedOrder); this.loadOrderSizes(order.id);
        if (this.customer?.id) this.loadClientOrders();
      }
    });
  }
  openInvoice(key: string, more = false): void {
    const requestId = ++this.detailRequestId;
    this.documentURL = '';
    this.run(this.api.request<ManualPage>('GET', `/danfe/${encodeURIComponent(key)}`, undefined, { cursor: more ? this.detailNext : '' }),
      page => {
        if (requestId !== this.detailRequestId) return;
        this.selectedInvoice = page.record; this.detailItems = more ? [...this.detailItems, ...page.items] : page.items; this.detailNext = page.next_cursor;
        if (page.record) this.invoiceInstallments[key] = page.record.installments || 3;
      }, () => requestId === this.detailRequestId);
  }
  loadDictionary(): void {
    this.run(this.api.request<{ fields: Record<string, string> }>('GET', '/danfe/fields'), result => this.fieldDictionary = result.fields);
  }
  editInvoiceSpread(invoice: ManualRecord): void {
    this.spreadInvoice = invoice;
    this.invoiceSpread = invoice.spread_percent ?? this.collections.find(c => c.collection_key === invoice.collection_key)?.spread_default_percent ?? 0;
  }
  updateInvoiceSpread(useCollection = false): void {
    if (!this.spreadInvoice) return;
    const percent = this.invoiceSpread;
    if (!useCollection && (percent === null || !Number.isFinite(percent) || percent < 0 || percent > 10000 || Math.abs(percent * 100 - Math.round(percent * 100)) > 0.000001)) {
      this.error = 'Informe um spread entre 0 e 10000%, com até duas casas decimais.'; return;
    }
    this.saveInvoiceSpread(this.spreadInvoice.key, useCollection ? {} : { spread_percent: percent });
  }
  reprocessInvoice(invoice: ManualRecord): void {
    if (this.loading) return;
    this.saveInvoiceSpread(invoice.key, {}, true);
  }
  private saveInvoiceSpread(key: string, body: object, reprocessed = false): void {
    this.message = '';
    this.run(this.api.request<ManualRecord>('POST', `/danfe/${encodeURIComponent(key)}/spread`, body),
      invoice => {
        this.rows = this.rows.map(row => row.key === key ? invoice : row);
        if (this.spreadInvoice?.key === key) this.spreadInvoice = undefined;
        this.message = reprocessed
          ? `Nota reprocessada com o spread atual da coleção (${invoice.spread_percent}%). Valores de venda atualizados.`
          : `Spread de ${invoice.spread_percent}% aplicado à nota. Valores de venda atualizados nos itens vinculados.`;
        if (this.selectedInvoice?.key === key) this.openInvoice(key);
        else if (this.selectedOrder && !this.selectedInvoice) this.openOrder(this.selectedOrder);
        if (this.customer?.id) this.loadClientOrders();
        this.lookup = undefined;
      });
  }
  prepareDownload(type: string): void {
    if (!this.selectedInvoice) return;
    this.run(this.api.request<{ url: string }>('GET', `/danfe/${this.selectedInvoice.key}/document`, undefined, { type }), result => this.documentURL = result.url);
  }
  async attachPDF(event: Event): Promise<void> {
    const file = (event.target as HTMLInputElement).files?.[0];
    if (!file || !this.selectedInvoice) return;
    const key = this.selectedInvoice.key;
    if (file.size > 2 * 1024 * 1024) { this.error = 'O PDF deve ter no máximo 2 MB.'; return; }
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      let binary = ''; bytes.forEach(b => binary += String.fromCharCode(b));
      this.run(this.api.request('POST', `/danfe/${key}/pdf`, { filename: file.name, content_base64: btoa(binary) }),
        () => { this.message = 'PDF anexado à nota.'; this.openInvoice(key); });
    } catch (e) { this.fail(e); }
  }
  openCustomer(id = ''): void {
    this.resetWebSpreadsheet();
    const requestId = ++this.customerRequestId;
    this.clientRequestId++;
    this.customer = undefined; this.clientOrderOptions = []; this.pricingDrafts = {}; this.bulkPricingChoice = undefined;
    this.clearExportSelection();
    this.clientFilters = { order_id: '', code: '', color: '', size: '', checked: '', use_csv_price: '' }; this.appliedClientFilters = {};
    this.clientInstallments = {};
    this.clientItems = []; this.clientNext = '';
    this.exportScope = 'all';
    if (!id) { this.customer = { name: '', status: 'draft' } as ManualRecord; return; }
    this.run(this.api.request<ManualRecord>('GET', `/customers-manual/${encodeURIComponent(id)}`),
      c => {
        this.customer = { ...c }; this.loadClientOrders();
        this.loadClientOrderOptions(id);
      }, () => requestId === this.customerRequestId);
  }
  closeCustomer(): void { this.resetWebSpreadsheet(); this.customerRequestId++; this.clientRequestId++; this.customer = undefined; this.pricingDrafts = {}; this.clearExportSelection(); }
  private resetWebSpreadsheet(): void {
    this.exportRequestId++; this.exportCancelled.next(); this.exporting = false; this.webSpreadsheet = undefined;
  }
  saveCustomer(): void {
    if (!this.customer) return;
    if (!this.validDate(this.customer.installment_start_date || '',!!this.customer.fixed_due_day)) return;
    const id = this.customer.id;
    const payload: Record<string, unknown> = { status: this.customer.status,
      installment_start_date: this.customer.installment_start_date || '', fixed_due_day: !!this.customer.fixed_due_day, expected_revision: this.customer.revision || 0 };
    this.customerFields.forEach(([key]) => payload[key] = String(this.customer?.[key] || ''));
    this.run(this.api.request<ManualRecord>(id ? 'PATCH' : 'POST', `/customers-manual${id ? '/' + encodeURIComponent(id) : ''}`, payload),
      c => { this.customer = c; this.message = 'Cliente salvo. Atualize os documentos abertos no app de etiquetas para usar as novas datas.'; if (this.view === 'customers-manual') this.load(); if (c.id) this.loadClientOrderOptions(c.id); });
  }
  loadClientOrders(more = false): void {
    if (!this.customer?.id) return;
    const id = this.customer.id, requestId = ++this.clientRequestId;
    this.bulkPricingChoice = undefined;
    this.bulkExportChoice = undefined;
    this.run(this.api.request<ManualPage>('GET', `/orders-manual/clients/${encodeURIComponent(id)}/orders`, undefined, { ...this.appliedClientFilters, cursor: more ? this.clientNext : '' }),
      page => {
        this.clientItems = more ? [...this.clientItems, ...page.items] : page.items; this.clientNext = page.next_cursor;
        page.items.forEach(item => this.clientInstallments[item.order_id] = item.installments || 3);
      }, () => id === this.customer?.id && requestId === this.clientRequestId);
  }
  applyClientFilters(): void {
    if (this.pricingDraftCount) { this.error = 'Salve ou descarte as alterações antes de mudar os filtros.'; return; }
    this.appliedClientFilters = Object.fromEntries(Object.entries(this.clientFilters).map(([key, value]) => [key, value.trim()]));
    this.loadClientOrders();
  }
  clearClientFilters(): void {
    this.clientFilters = { order_id: '', code: '', color: '', size: '', checked: '', use_csv_price: '' }; this.applyClientFilters();
  }
  private pricingKey(item: ManualRecord): string { return `${item.order_id}#${item.id}`; }
  get exportSelectionCount(): number { return this.exportSelection.size; }
  isExportSelected(item: ManualRecord): boolean { return this.exportSelection.has(this.pricingKey(item)); }
  get exportSelectionHiddenCount(): number { return Math.max(0, this.exportSelectionCount - this.clientItems.filter(item => this.isExportSelected(item)).length); }
  get exportAllSelected(): boolean { return this.bulkExportChoice ?? (this.clientItems.length > 0 && this.clientItems.every(item => this.isExportSelected(item))); }
  get exportSelectionIndeterminate(): boolean { return !this.exportAllSelected && this.clientItems.some(item => this.isExportSelected(item)); }
  private setExportSelected(item: ManualRecord, selected: boolean): void {
    const key = this.pricingKey(item);
    if (selected) this.exportSelection.set(key, { id: item.id, order_id: item.order_id });
    else this.exportSelection.delete(key);
  }
  toggleExportItem(item: ManualRecord, selected: boolean): void {
    if (this.loading) return;
    this.bulkExportChoice = undefined; this.setExportSelected(item, selected);
  }
  clearExportSelection(): void { this.exportSelection.clear(); this.bulkExportChoice = undefined; }
  toggleAllExportItems(selected: boolean): void {
    if (!this.customer?.id || this.loading) return;
    const cid = this.customer.id, generation = this.customerRequestId;
    this.run(this.api.allClientItems(cid, this.appliedClientFilters), items => {
      items.forEach(item => this.setExportSelected(item, selected)); this.bulkExportChoice = selected;
      this.message = `${items.length} item(ns) dos filtros ${selected ? 'marcados' : 'desmarcados'} para exportação, incluindo todas as páginas.`;
    }, () => cid === this.customer?.id && generation === this.customerRequestId);
  }
  get pricingDraftCount(): number { return Object.keys(this.pricingDrafts).length; }
  pricingChoice(item: ManualRecord): boolean { return this.pricingDrafts[this.pricingKey(item)]?.value ?? !!item.use_csv_price; }
  setPricingChoice(item: ManualRecord, value: boolean): void {
    const key = this.pricingKey(item);
    if (value === !!item.use_csv_price) delete this.pricingDrafts[key];
    else this.pricingDrafts[key] = { item, value };
  }
  togglePricing(item: ManualRecord, value: boolean): void { this.bulkPricingChoice = undefined; this.setPricingChoice(item, value); }
  get pricingAllChecked(): boolean { return this.bulkPricingChoice ?? (this.clientItems.length > 0 && this.clientItems.every(item => this.pricingChoice(item))); }
  get pricingIndeterminate(): boolean { return !this.pricingAllChecked && this.clientItems.some(item => this.pricingChoice(item)); }
  toggleAllPricing(value: boolean): void {
    if (!this.customer?.id || this.loading) return;
    const id = this.customer.id;
    this.run(this.api.allClientItems(id, this.appliedClientFilters), items => {
      items.forEach(item => this.setPricingChoice(item, value)); this.bulkPricingChoice = value;
      this.message = `${items.length} item(ns) dos filtros abrangidos, incluindo todas as páginas. Salve as alterações para aplicar.`;
    }, () => this.customer?.id === id);
  }
  previewSale(item: ManualRecord): number {
    if (item.manual_sale) return item.sale_price_cents || 0;
    const base = this.pricingChoice(item) ? item.value_cents || 0 : item.cost_price_cents || 0;
    const factor = 10000 + Math.round((item.spread_percent || 0) * 100);
    return Math.floor(base / 10000) * factor + Math.floor(((base % 10000) * factor + 5000) / 10000);
  }
  get clientLoadedTotal(): number { return this.clientItems.reduce((total, item) => total + this.previewSale(item), 0); }
  discardPricing(): void { this.pricingDrafts = {}; this.bulkPricingChoice = undefined; this.loadClientOrders(); }
  savePricing(): void {
    if (!this.customer?.id || !this.pricingDraftCount || this.loading) return;
    const id = this.customer.id;
    const grouped = new Map<string, { item: ManualRecord; value: boolean }[]>();
    Object.values(this.pricingDrafts).forEach(draft => grouped.set(draft.item.order_id, [...(grouped.get(draft.item.order_id) || []), draft]));
    const batches: { orderId: string; drafts: { item: ManualRecord; value: boolean }[] }[] = [];
    grouped.forEach((drafts, orderId) => { for (let i = 0; i < drafts.length; i += 90) batches.push({ orderId, drafts: drafts.slice(i, i + 90) }); });
    let saved = 0;
    this.run(from(batches).pipe(
      concatMap(batch => this.api.request<{ items: ManualRecord[] }>('PATCH', `/orders-manual/${encodeURIComponent(batch.orderId)}/clients/${encodeURIComponent(id)}/pricing`, {
        items: batch.drafts.map(draft => ({ id: draft.item.id, expected_revision: draft.item.revision || 0, use_csv_price: draft.value }))
      }).pipe(tap(result => {
        saved += batch.drafts.length;
        batch.drafts.forEach(draft => delete this.pricingDrafts[this.pricingKey(draft.item)]);
        const updated = new Map(result.items.map(item => [this.pricingKey(item), item]));
        this.clientItems = this.clientItems.map(item => updated.get(this.pricingKey(item)) || item);
      }))), toArray(),
      catchError(error => {
        this.message = saved ? `${saved} item(ns) salvos. A operação parou; confira os itens restantes e atualize a consulta antes de tentar novamente.` : '';
        return throwError(() => error);
      })
    ), () => {
      this.message = `${saved} item(ns) salvos. Os novos pedidos completos e exportações usarão a base escolhida. Atualize a busca no app de etiquetas.`;
      this.loadClientOrders(); if (this.selectedOrder) this.openOrder(this.selectedOrder);
    }, () => this.customer?.id === id);
  }
  exportClientOrder(): void {
    if (!this.customer?.id || this.loading || this.pricingDraftCount) return;
    if (this.exportScope === 'selected' && !this.exportSelectionCount) {
      this.error = 'Marque os itens na primeira coluna da tabela antes de exportar os selecionados.'; return;
    }
    const cid = this.customer.id;
    const scope = this.exportScope;
    const filters = { ...this.appliedClientFilters };
    const oid = scope === 'filtered' ? filters['order_id'] : this.clientFilters['order_id'];
    const format = this.exportFormat;
    const layout = this.exportPdfLayout;
    const generation = this.customerRequestId, requestId = ++this.exportRequestId;
    const current = () => cid === this.customer?.id && generation === this.customerRequestId && requestId === this.exportRequestId;
    this.exporting = true; this.message = '';
    const payment = format === 'WEB_SPREADSHEET_PAYMENT';
    const documents = this.exportData.documents({ clientId: cid, scope, orderId: oid, filters, selection: [...this.exportSelection.values()], includePaymentData: payment });
    this.run<WebSpreadsheetData | undefined>(documents.pipe(
      concatMap(docs => {
        if (!current()) return of(undefined);
        if (format === 'WEB_SPREADSHEET') return of(manualWebSpreadsheet(docs, scope));
        if (format === 'WEB_SPREADSHEET_PAYMENT') return of(manualPaymentWebSpreadsheet(docs, scope));
        if (!docs.length) throw new Error('Este cliente ainda não tem pedidos para exportar.');
        return from(exportManualOrder(combineManualOrders(docs), format, layout)).pipe(map(() => undefined));
      }),
      catchError(error => {
        // An explicitly chosen order can have lost its last unit since the options were loaded.
        const message = error?.error?.message || error?.message;
        if ((format === 'WEB_SPREADSHEET' || payment) && message === 'pedido sem itens para este cliente') return of(payment ? manualPaymentWebSpreadsheet([], scope) : manualWebSpreadsheet([], scope));
        return throwError(() => error);
      }),
      takeUntil(this.exportCancelled),
      finalize(() => { if (requestId === this.exportRequestId) this.exporting = false; })
    ), sheet => {
      if (sheet) {
        this.webSpreadsheet = sheet;
        this.message = spreadsheetRowCount(sheet) ? 'Planilha gerada com os valores de venda salvos.' : 'Nenhum item encontrado para esta exportação.';
      } else this.message = 'Arquivo exportado com os valores de venda salvos.';
    }, current);
  }
  searchEAN(): void {
    this.run(this.api.request<NonNullable<ManualAdminComponent['lookup']>>('GET', `/danfe/ean/${encodeURIComponent(this.ean.trim())}/orders`, undefined,
      { brand: this.filters['brand'], collection_key: this.filters['collection_key'] }), value => this.lookup = value);
  }
  uncheck(item: ManualRecord): void {
    const reason = prompt('Informe o motivo para desfazer a conferência desta unidade:');
    if (!reason?.trim()) return;
    this.run(this.api.request('POST', '/printing/items/uncheck', { order_id: item.order_id, item_id: item.id, reason: reason.trim() }),
      () => { this.message = 'Conferência desfeita e registrada no histórico.'; if (this.selectedOrder) this.openOrder(this.selectedOrder); if (this.customer) this.loadClientOrders(); });
  }
  chooseFile(event: Event, kind: string): void {
    this.file = (event.target as HTMLInputElement).files?.[0]; this.uploadKind = kind;
    this.preview = undefined; this.fileBody = undefined; this.resolutions = {}; this.error = ''; this.message = '';
  }
  async previewFile(): Promise<void> {
    if (!this.file) return;
    if (this.file.size > 2 * 1024 * 1024) { this.error = 'O arquivo deve ter no máximo 2 MB.'; return; }
    if (this.uploadKind === 'csv' && !this.selectedOrder) { this.error = 'Abra ou crie um pedido antes de importar o CSV.'; return; }
    const collection = this.selectedOrder?.collection_key || this.filters['collection_key'];
    if (!collection) { this.error = 'Selecione a marca e a coleção.'; return; }
    try {
      const bytes = new Uint8Array(await this.file.arrayBuffer());
      let binary = ''; bytes.forEach(b => binary += String.fromCharCode(b));
      this.fileBody = { filename: this.file.name, content_base64: btoa(binary), collection_key: collection,
        order_id: this.selectedOrder?.id || '', import_nonce: this.intentional && this.uploadKind === 'csv' ? crypto.randomUUID() : '' };
      this.run(this.api.request<ImportPreview>('POST', this.uploadPath(), { ...this.fileBody, dry_run: true }),
        value => { this.preview = value; });
    } catch (e) { this.fail(e); }
  }
  uploadPath(): string { return this.uploadKind === 'xml' ? '/danfe/import-file' : `/orders-manual/${this.selectedOrder?.id}/import-file`; }
  confirmImport(): void {
    if (!this.ready || !this.fileBody) return;
    this.run(this.api.request<ImportPreview>('POST', this.uploadPath(), { ...this.fileBody, dry_run: false, client_resolutions: this.resolutions }),
      result => {
        this.message = result.already_imported ? 'Arquivo já importado; nenhum item duplicado.' : `Importação concluída: ${result.row_count ?? result.item_count ?? 0} itens.`;
        this.preview = undefined; this.fileBody = undefined; this.file = undefined;
        if (this.selectedOrder) { this.openOrder(this.selectedOrder); this.loadOrderSizes(this.selectedOrder.id); } else this.load();
      });
  }
  ngOnDestroy(): void { this.cancelCompleteExport(); this.completeExportCancelled.complete(); this.destroyed.next(); this.destroyed.complete(); this.exportCancelled.complete(); }
}
