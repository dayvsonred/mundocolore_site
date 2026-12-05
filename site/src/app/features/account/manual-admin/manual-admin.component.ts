import { Component, OnInit } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { forkJoin, Observable } from 'rxjs';
import { finalize } from 'rxjs/operators';
import { ImportPreview, ManualOrdersService, ManualPage, ManualRecord } from '../../../core/services/manual-orders.service';
import { ProductBrandRecord, ProductCollectionRecord, ProductService } from '../../../core/services/product.service';

@Component({
  selector: 'app-manual-admin', templateUrl: './manual-admin.component.html', styleUrls: ['./manual-admin.component.scss']
})
export class ManualAdminComponent implements OnInit {
  view = 'orders-manual';
  rows: ManualRecord[] = [];
  brands: ProductBrandRecord[] = [];
  collections: ProductCollectionRecord[] = [];
  filters: Record<string, string> = { brand: '', collection_key: '', q: '', status: '' };
  next = '';
  loading = false;
  private pendingRequests = 0;
  message = '';
  error = '';
  orderName = '';
  selectedOrder?: ManualRecord;
  selectedInvoice?: ManualRecord;
  customer?: ManualRecord;
  detailItems: ManualRecord[] = [];
  history: ManualRecord[] = [];
  detailNext = '';
  clientItems: ManualRecord[] = [];
  clientNext = '';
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
    ['name', 'Nome'], ['phone', 'Telefone / WhatsApp'], ['email', 'E-mail'], ['postal_code', 'CEP'],
    ['street', 'Logradouro'], ['number', 'Número'], ['complement', 'Complemento'], ['neighborhood', 'Bairro'],
    ['city', 'Cidade'], ['state', 'UF'], ['notes', 'Observações']
  ];

  constructor(private api: ManualOrdersService, private products: ProductService, private route: ActivatedRoute) {}
  ngOnInit(): void {
    this.route.data.subscribe(data => {
      this.view = String(data['view'] || 'orders-manual');
      this.selectedOrder = undefined; this.selectedInvoice = undefined; this.customer = undefined;
      this.filters = { brand: '', collection_key: '', q: '', status: '' }; this.load();
    });
    forkJoin({ brands: this.products.getBrands(), collections: this.products.getCollections() }).subscribe({
      next: options => { this.brands = options.brands; this.collections = options.collections; },
      error: e => this.fail(e)
    });
  }
  get title(): string { return this.view === 'customers-manual' ? 'Clientes manuais' : this.view === 'danfe' ? 'Notas DANFE' : 'Pedidos manuais'; }
  get filteredCollections(): ProductCollectionRecord[] { return this.collections.filter(c => !this.filters['brand'] || (c.brand_key || c.brand) === this.filters['brand']); }
  get candidateNames(): string[] { return Object.keys(this.preview?.client_candidates || {}).filter(k => (this.preview?.client_candidates?.[k] || []).length > 0); }
  candidates(name: string): ManualRecord[] { return this.preview?.client_candidates?.[name] || []; }
  get ready(): boolean {
    return !!this.preview && !this.preview.already_imported && !(this.preview.preview?.errors.length) &&
      this.candidateNames.every(name => !!this.resolutions[name]);
  }
  run<T>(work: Observable<T>, done: (value: T) => void): void {
    this.pendingRequests++; this.loading = true; this.error = '';
    work.pipe(finalize(() => { this.pendingRequests--; this.loading = this.pendingRequests > 0; })).subscribe({ next: done, error: e => this.fail(e) });
  }
  fail(e: any): void { this.error = e?.error?.message || e?.message || 'Não foi possível concluir a operação.'; }
  load(more = false): void {
    this.run(this.api.request<ManualPage>('GET', `/${this.view}`, undefined, { ...this.filters, cursor: more ? this.next : '' }),
      page => { this.rows = more ? [...this.rows, ...page.items] : page.items; this.next = page.next_cursor; });
  }
  createOrder(): void {
    if (!this.orderName.trim() || !this.filters['collection_key']) { this.error = 'Preencha o nome do pedido e selecione a coleção.'; return; }
    this.run(this.api.request<ManualRecord>('POST', '/orders-manual', { name: this.orderName, collection_key: this.filters['collection_key'] }),
      order => { this.orderName = ''; this.selectedOrder = order; this.detailItems = []; this.history = []; this.detailNext = ''; this.message = 'Pedido criado. Agora importe o CSV.'; this.load(); });
  }
  openOrder(row: ManualRecord, more = false): void {
    if (this.selectedOrder?.id !== row.id) { this.preview = undefined; this.fileBody = undefined; this.file = undefined; }
    this.selectedInvoice = undefined;
    this.run(this.api.request<ManualPage>('GET', `/orders-manual/${encodeURIComponent(row.id)}`, undefined, { cursor: more ? this.detailNext : '' }),
      page => { this.selectedOrder = page.record; this.detailItems = more ? [...this.detailItems, ...page.items] : page.items; this.detailNext = page.next_cursor; this.history = page.imports || []; });
  }
  openInvoice(key: string, more = false): void {
    this.documentURL = '';
    this.run(this.api.request<ManualPage>('GET', `/danfe/${encodeURIComponent(key)}`, undefined, { cursor: more ? this.detailNext : '' }),
      page => { this.selectedInvoice = page.record; this.detailItems = more ? [...this.detailItems, ...page.items] : page.items; this.detailNext = page.next_cursor; });
  }
  loadDictionary(): void {
    this.run(this.api.request<{ fields: Record<string, string> }>('GET', '/danfe/fields'), result => this.fieldDictionary = result.fields);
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
    this.clientItems = []; this.clientNext = '';
    if (!id) { this.customer = { name: '', status: 'draft' } as ManualRecord; return; }
    this.run(this.api.request<ManualRecord>('GET', `/customers-manual/${encodeURIComponent(id)}`),
      c => { this.customer = { ...c }; this.loadClientOrders(); });
  }
  saveCustomer(): void {
    if (!this.customer) return;
    const id = this.customer.id;
    const payload: Record<string, string> = { status: this.customer.status };
    this.customerFields.forEach(([key]) => payload[key] = String(this.customer?.[key] || ''));
    this.run(this.api.request<ManualRecord>(id ? 'PATCH' : 'POST', `/customers-manual${id ? '/' + encodeURIComponent(id) : ''}`, payload),
      c => { this.customer = c; this.message = 'Cliente salvo.'; if (this.view === 'customers-manual') this.load(); });
  }
  loadClientOrders(more = false): void {
    if (!this.customer?.id) return;
    this.run(this.api.request<ManualPage>('GET', `/orders-manual/clients/${encodeURIComponent(this.customer.id)}/orders`, undefined, { cursor: more ? this.clientNext : '' }),
      page => { this.clientItems = more ? [...this.clientItems, ...page.items] : page.items; this.clientNext = page.next_cursor; });
  }
  searchEAN(): void {
    this.run(this.api.request<NonNullable<ManualAdminComponent['lookup']>>('GET', `/danfe/ean/${encodeURIComponent(this.ean.trim())}/orders`, undefined,
      { brand: this.filters['brand'], collection_key: this.filters['collection_key'] }), value => this.lookup = value);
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
        if (this.selectedOrder) this.openOrder(this.selectedOrder); else this.load();
      });
  }
}
