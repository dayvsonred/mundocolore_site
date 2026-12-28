import { Component, OnDestroy, OnInit } from '@angular/core';
import { Subject } from 'rxjs';
import { finalize, takeUntil } from 'rxjs/operators';
import { CompleteManualOrder, ManualOrderCompleteService } from '../../../core/services/manual-order-complete.service';
import { ManualRecord } from '../../../core/services/manual-orders.service';
import { BILLING_TEMPLATE, billingMessage, BillingRow, BillingSource, billingSource, billingTotal } from './manual-billing.model';
import { BillingAction, BillingActionRequest, BillingContacts, BillingPixKey, BillingRecord, billingRecordKey, ManualBillingService, whatsappMessageLink, whatsappPhone } from '../../../core/services/manual-billing.service';

interface PendingBillingAction { orderId: string; orderName: string; request: BillingActionRequest; }

@Component({ selector: 'app-manual-billing', templateUrl: './manual-billing.component.html', styleUrls: ['./manual-billing.component.scss'] })
export class ManualBillingComponent implements OnInit, OnDestroy {
  orders: ManualRecord[] = [];
  orderId = '';
  snapshot?: CompleteManualOrder;
  source?: BillingSource;
  loading = false;
  loadingOrders = false;
  error = '';
  status = '';
  progress = '';
  clientFilter = '';
  numberFilter = '';
  installmentMax = 1;
  dueFrom = '';
  dueTo = '';
  pix = '';
  pixKeys: BillingPixKey[] = [];
  pixKeyId = '';
  pixError = '';
  showPixForm = false;
  newPixLabel = '';
  newPixKind: 'pix' | 'cnpj' = 'pix';
  newPixValue = '';
  savingPix = false;
  selectedClients: { id: string; name: string }[] = [];
  contacts = new Map<string, BillingContacts>();
  contactsLoading = new Set<string>();
  private contactsFailed = new Set<string>();
  contactError = '';
  contactId = '';
  recipientClientId = '';
  phone = '';
  private phoneEdited = false;
  showContactForm = false;
  newContactClientId = '';
  newContactLabel = '';
  newContactPhone = '';
  savingContact = false;
  records = new Map<string, BillingRecord>();
  private currentClientByItem = new Map<string, string>();
  recordsLoading = false;
  recordsError = '';
  history: BillingAction[] = [];
  historyNext = '';
  historyLoading = false;
  historyError = '';
  historyDetail?: BillingAction;
  recording = false;
  pendingAction?: PendingBillingAction;
  actionError = '';
  template = BILLING_TEMPLATE;
  includeItems = true;
  message = '';
  totalCents = 0;
  selectedClient = '';
  selected = new Map<string, BillingRow>();
  pageRows: BillingRow[] = [];
  page = 0;
  readonly pageSize = 100;
  matching?: number[];
  private cancelled = new Subject<void>();
  private destroyed = new Subject<void>();

  constructor(private completeOrders: ManualOrderCompleteService, private billing: ManualBillingService) {}
  ngOnInit(): void { this.loadOrders(); this.loadPixKeys(); }
  loadOrders(): void {
    this.loadingOrders = true; this.error = '';
    this.completeOrders.orders().pipe(takeUntil(this.destroyed), finalize(() => this.loadingOrders = false)).subscribe({
      next: orders => this.orders = orders,
      error: e => this.fail(e)
    });
  }
  loadOrder(): void {
    if (this.recording) return;
    this.cancelled.next(); this.loading = false; this.snapshot = undefined; this.source = undefined; this.matching = undefined;
    this.contactsLoading.clear(); this.contactsFailed.clear(); this.contacts.clear(); this.contactError = ''; this.showContactForm = false;
    this.records.clear(); this.currentClientByItem.clear(); this.recordsError = ''; this.history = []; this.historyNext = ''; this.historyDetail = undefined;
    this.pageRows = []; this.page = 0; this.clearSelection(); this.error = ''; this.status = ''; this.progress = '';
    this.clientFilter = ''; this.numberFilter = ''; this.dueFrom = ''; this.dueTo = '';
    this.installmentMax = 1;
    if (!this.orderId) return;
    this.loading = true;
    this.completeOrders.load(this.orderId, true, text => this.progress = text).pipe(
      takeUntil(this.cancelled), takeUntil(this.destroyed), finalize(() => this.loading = false)
    ).subscribe({ next: snapshot => {
      try { this.source = billingSource(snapshot); this.snapshot = snapshot; this.installmentMax = Math.max(1, ...snapshot.documents.map(doc => doc.installments)); this.currentClientByItem = new Map(snapshot.items.map(item => [item.id, item.client_id])); this.showPage(0); this.loadRecords(); this.loadHistory(); }
      catch (e) { this.fail(e); }
    }, error: e => this.fail(e) });
  }
  get count(): number { return this.matching?.length ?? this.source?.length ?? 0; }
  get pageCount(): number { return Math.max(1, Math.ceil(this.count / this.pageSize)); }
  get allPageSelected(): boolean { return !!this.pageRows.length && this.pageRows.every(row => this.selected.has(row.key)); }
  get pageIndeterminate(): boolean { return !this.allPageSelected && this.pageRows.some(row => this.selected.has(row.key)); }
  showPage(page: number): void {
    this.page = Math.min(Math.max(0, page), this.pageCount - 1);
    const start = this.page * this.pageSize, end = Math.min(this.count, start + this.pageSize);
    this.pageRows = Array.from({ length: end - start }, (_, index) => this.source!.rowAt(this.matching ? this.matching[start + index] : start + index));
  }
  applyFilters(): void {
    this.error = '';
    if (this.dueFrom && this.dueTo && this.dueFrom > this.dueTo) { this.error = 'A data inicial deve ser anterior ou igual à data final.'; return; }
    const normalize = (value: string) => value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLocaleLowerCase('pt-BR');
    const query = normalize(this.clientFilter.trim());
    this.matching = undefined;
    if (query || this.numberFilter || this.dueFrom || this.dueTo) {
      this.matching = [];
      for (let index = 0; index < (this.source?.length ?? 0); index++) {
        const row = this.source!.rowAt(index);
        if (query && !normalize(row.client).includes(query) || this.numberFilter && row.number !== Number(this.numberFilter) ||
          this.dueFrom && (!row.dueDate || row.dueDate < this.dueFrom) || this.dueTo && (!row.dueDate || row.dueDate > this.dueTo)) continue;
        this.matching.push(index);
      }
    }
    this.showPage(0);
  }
  clearFilters(): void { this.clientFilter = ''; this.numberFilter = ''; this.dueFrom = ''; this.dueTo = ''; this.applyFilters(); }
  toggle(row: BillingRow, checked: boolean): void {
    if (checked) { this.selected.delete(row.key); this.selected.set(row.key, row); } else this.selected.delete(row.key);
    this.updateMessage();
  }
  togglePage(checked: boolean): void {
    this.pageRows.forEach(row => { if (checked && !this.selected.has(row.key)) this.selected.set(row.key, row); else if (!checked) this.selected.delete(row.key); });
    this.updateMessage();
  }
  clearSelection(): void { this.selected.clear(); this.updateMessage(); }
  updateMessage(): void {
    this.status = '';
    const rows = [...this.selected.values()];
    try {
      this.totalCents = billingTotal(rows); this.selectedClient = rows[rows.length - 1]?.client || '';
      this.message = billingMessage(rows, this.pix, this.template, new Date(), this.includeItems);
      this.refreshRecipients(rows);
    } catch (e) { this.message = ''; this.fail(e); }
  }
  restoreTemplate(): void { this.template = BILLING_TEMPLATE; this.updateMessage(); }
  loadPixKeys(): void {
    this.pixError = '';
    this.billing.keys().pipe(takeUntil(this.destroyed)).subscribe({ next: result => this.pixKeys = result.items, error: e => this.pixError = this.errorText(e) });
  }
  choosePix(): void {
    const key = this.pixKeys.find(item => item.id === this.pixKeyId);
    if (key) { this.pix = key.value; this.updateMessage(); }
  }
  editPix(): void { if (this.pixKeys.find(key => key.id === this.pixKeyId)?.value !== this.pix) this.pixKeyId = ''; this.updateMessage(); }
  openPixForm(): void { this.newPixValue = this.pix; this.showPixForm = true; this.pixError = ''; }
  savePixKey(): void {
    if (this.savingPix || !this.newPixLabel.trim() || !this.newPixValue.trim()) return;
    this.savingPix = true; this.pixError = '';
    this.billing.saveKey({ label: this.newPixLabel.trim(), kind: this.newPixKind, value: this.newPixValue.trim() }).pipe(
      takeUntil(this.destroyed), finalize(() => this.savingPix = false)
    ).subscribe({ next: key => {
      this.pixKeys = [...this.pixKeys.filter(item => item.id !== key.id), key].sort((a, b) => a.label.localeCompare(b.label));
      this.pixKeyId = key.id; this.choosePix(); this.showPixForm = false; this.newPixLabel = '';
    }, error: e => this.pixError = this.errorText(e) });
  }
  private refreshRecipients(rows: BillingRow[]): void {
    const clients = new Map<string, string>(); rows.forEach(row => clients.set(row.clientId, row.client));
    this.selectedClients = [...clients].map(([id, name]) => ({ id, name }));
    if (!clients.has(this.recipientClientId)) {
      this.recipientClientId = rows[rows.length - 1]?.clientId || ''; this.contactId = ''; this.phone = ''; this.phoneEdited = false;
    }
    this.selectedClients.forEach(client => this.loadContacts(client.id));
    this.fillPhone();
  }
  private loadContacts(client: string): void {
    if (this.contacts.has(client) || this.contactsLoading.has(client) || this.contactsFailed.has(client)) return;
    this.contactsLoading.add(client);
    this.billing.contacts(client).pipe(takeUntil(this.cancelled), takeUntil(this.destroyed), finalize(() => this.contactsLoading.delete(client))).subscribe({
      next: result => { this.contacts.set(client, result); this.fillPhone(); },
      error: e => { this.contactsFailed.add(client); this.contactError = this.errorText(e); }
    });
  }
  retryContacts(): void { this.contactsFailed.clear(); this.contactError = ''; this.selectedClients.forEach(client => this.loadContacts(client.id)); }
  get contactOptions(): { key: string; clientId: string; name: string; phone: string; label: string }[] {
    return this.selectedClients.flatMap(client => (this.contacts.get(client.id)?.items || []).map(contact => ({
      key: JSON.stringify([client.id, contact.id]), clientId: client.id, name: client.name, phone: contact.phone, label: contact.label
    })));
  }
  private fillPhone(): void {
    if (this.phoneEdited) return;
    const page = this.contacts.get(this.recipientClientId);
    if (!page) return;
    this.phone = page.items.length ? this.contactPhone(page.items[0].phone) : page.primary_phone || '';
    this.contactId = page.items.length ? JSON.stringify([page.client_id, page.items[0].id]) : '';
  }
  chooseContact(): void {
    const option = this.contactOptions.find(contact => contact.key === this.contactId);
    if (option) { this.recipientClientId = option.clientId; this.phone = this.contactPhone(option.phone); this.phoneEdited = true; }
  }
  private contactPhone(phone: string): string { return /^\d{8,11}$/.test(phone) ? '+' + phone : phone; }
  editPhone(): void { this.phoneEdited = true; this.contactId = ''; }
  openContactForm(): void {
    this.newContactClientId = this.recipientClientId || this.selectedClients[0]?.id || ''; this.newContactPhone = this.phone;
    this.newContactLabel = ''; this.showContactForm = true; this.contactError = '';
  }
  saveContact(): void {
    const client = this.newContactClientId, page = this.contacts.get(client);
    if (this.savingContact || !page || !this.selectedClients.some(item => item.id === client) || !whatsappPhone(this.newContactPhone)) return;
    this.savingContact = true; this.contactError = '';
    const phone = whatsappPhone(this.newContactPhone);
    this.billing.saveContact(client, { label: this.newContactLabel.trim(), phone: '+' + phone, expected_revision: page.revision }).pipe(
      takeUntil(this.cancelled), takeUntil(this.destroyed), finalize(() => this.savingContact = false)
    ).subscribe({ next: result => {
      this.contacts.set(client, result); this.recipientClientId = client; this.phone = this.contactPhone(phone); this.phoneEdited = true;
      const contact = result.items.find(item => item.phone === phone); this.contactId = contact ? JSON.stringify([client, contact.id]) : '';
      this.showContactForm = false;
    }, error: e => { this.contactError = this.errorText(e); this.contacts.delete(client); this.contactsFailed.delete(client); this.loadContacts(client); } });
  }
  get validNewContact(): boolean { return !!whatsappPhone(this.newContactPhone); }
  get whatsappLink(): string { return whatsappMessageLink(this.phone, this.message); }
  get actionBlocked(): boolean { return this.recording || !!this.pendingAction || !this.message || !this.snapshot; }
  private captureAction(source: 'copy' | 'whatsapp'): PendingBillingAction {
    if (!this.snapshot) throw new Error('Selecione um pedido.');
    const request: BillingActionRequest = {
      request_id: crypto.randomUUID(), source, message: this.message, pix: this.pix, pix_key_id: this.pixKeyId,
      phone: this.phone, recipient_client_id: this.recipientClientId, expected_order_revision: this.snapshot.order.revision || 0,
      rows: [...this.selected.values()].map(row => ({ client_id: row.clientId, item_id: row.itemId, installment: row.number, amount_cents: row.amountCents, due_date: row.dueDate }))
    };
    if (new Blob([request.message]).size > 1024 * 1024 || new Blob([JSON.stringify(request)]).size > 3 * 1024 * 1024 || request.rows.length > 20000) {
      throw new Error('A mensagem ou seleção é muito extensa para um registro. Selecione um lote menor.');
    }
    return { orderId: this.snapshot.order.id, orderName: this.snapshot.order.name, request };
  }
  async copyMessage(): Promise<void> {
    if (this.actionBlocked) return;
    this.actionError = ''; let action: PendingBillingAction;
    try { action = this.captureAction('copy'); } catch (e) { this.actionError = this.errorText(e); return; }
    this.recording = true;
    try { await navigator.clipboard.writeText(action.request.message); }
    catch { this.recording = false; this.status = 'Não foi possível copiar. Selecione o texto para copiar manualmente; nenhum registro foi criado.'; return; }
    this.persistAction(action);
  }
  openWhatsApp(event: MouseEvent): void {
    if (this.actionBlocked || !this.whatsappLink) { event.preventDefault(); return; }
    this.actionError = '';
    try { this.persistAction(this.captureAction('whatsapp')); } catch (e) { event.preventDefault(); this.actionError = this.errorText(e); }
  }
  private persistAction(action: PendingBillingAction): void {
    this.pendingAction = action; this.recording = true; this.actionError = '';
    this.billing.record(action.orderId, action.request).pipe(takeUntil(this.destroyed), finalize(() => this.recording = false)).subscribe({
      next: saved => {
        if (this.orderId === action.orderId) {
          this.mergeRecords(action.request.rows.map(row => ({ ...row, order_id: action.orderId, event_id: saved.id, recorded_at: saved.recorded_at, source: saved.source, created_by: saved.created_by })));
          this.history = [saved, ...this.history.filter(item => item.id !== saved.id)].sort((a, b) => b.recorded_at.localeCompare(a.recorded_at));
        }
        this.pendingAction = undefined; this.status = action.request.source === 'copy' ? 'Mensagem copiada e registro salvo.' : 'Acionamento do WhatsApp registrado.';
      }, error: e => {
        if (e?.status === 400 || e?.status === 409) {
          this.pendingAction = undefined;
          this.actionError = `A ação foi realizada, mas o registro foi recusado: ${this.errorText(e)} Atualize o pedido antes de uma nova ação.`;
        } else this.actionError = `A ação foi realizada, mas o registro está pendente: ${this.errorText(e)}`;
      }
    });
  }
  retryAction(): void { if (this.pendingAction && !this.recording) this.persistAction(this.pendingAction); }
  private mergeRecords(rows: BillingRecord[]): void {
    rows.forEach(row => {
      const key = billingRecordKey({ ...row, client_id: this.currentClientByItem.get(row.item_id) || row.client_id }), current = this.records.get(key);
      if (!current || row.recorded_at > current.recorded_at || row.recorded_at === current.recorded_at && row.event_id > current.event_id) this.records.set(key, row);
    });
  }
  loadRecords(): void {
    this.recordsLoading = true; this.recordsError = '';
    this.billing.records(this.orderId).pipe(takeUntil(this.cancelled), takeUntil(this.destroyed), finalize(() => this.recordsLoading = false)).subscribe({
      next: rows => this.mergeRecords(rows), error: e => this.recordsError = this.errorText(e)
    });
  }
  loadHistory(more = false): void {
    if (this.historyLoading) return;
    this.historyLoading = true; this.historyError = '';
    this.billing.history(this.orderId, more ? this.historyNext : '').pipe(takeUntil(this.cancelled), takeUntil(this.destroyed), finalize(() => this.historyLoading = false)).subscribe({
      next: page => {
        const entries = new Map(this.history.map(entry => [entry.id, entry])); page.items.forEach(entry => entries.set(entry.id, entry));
        this.history = [...entries.values()].sort((a, b) => b.recorded_at.localeCompare(a.recorded_at)); this.historyNext = page.next_cursor;
      }, error: e => this.historyError = this.errorText(e)
    });
  }
  showHistoryMessage(action: BillingAction): void {
    this.historyError = '';
    this.billing.action(this.orderId, action.id).pipe(takeUntil(this.cancelled), takeUntil(this.destroyed)).subscribe({ next: detail => this.historyDetail = detail, error: e => this.historyError = this.errorText(e) });
  }
  private errorText(e: any): string { return e?.error?.message || e?.message || 'Não foi possível concluir a operação.'; }
  trackRow(_index: number, row: BillingRow): string { return row.key; }
  private fail(e: any): void { this.error = e?.error?.message || e?.message || 'Não foi possível carregar os dados.'; }
  ngOnDestroy(): void { this.cancelled.next(); this.cancelled.complete(); this.destroyed.next(); this.destroyed.complete(); }
}
