import { CommonModule } from '@angular/common';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { FormsModule } from '@angular/forms';
import { of, Subject, throwError } from 'rxjs';
import { completeOrderFixture } from '../../../../testing/manual-complete-order.fixture';
import { CompleteManualOrder, ManualOrderCompleteService } from '../../../core/services/manual-order-complete.service';
import { ManualBillingComponent } from './manual-billing.component';
import { BILLING_TEMPLATE, billingMessage, BillingRow, billingSource, billingSummary, billingTotal } from './manual-billing.model';
import { BillingAction, ManualBillingService } from '../../../core/services/manual-billing.service';

describe('Manual billing', () => {
  let component: ManualBillingComponent, fixture: ComponentFixture<ManualBillingComponent>, api: jasmine.SpyObj<ManualOrderCompleteService>;
  let billing: jasmine.SpyObj<ManualBillingService>;
  beforeEach(async () => {
    api = jasmine.createSpyObj('completeOrders', ['orders', 'load']); api.orders.and.returnValue(of([completeOrderFixture().order]));
    api.load.and.returnValue(of(completeOrderFixture()));
    billing = jasmine.createSpyObj('billing', ['keys', 'saveKey', 'contacts', 'saveContact', 'records', 'record', 'history', 'action']);
    billing.keys.and.returnValue(of({ items: [] })); billing.records.and.returnValue(of([])); billing.history.and.returnValue(of({ items: [], next_cursor: '' }));
    billing.contacts.and.callFake(client => of({ client_id: client, client_name: client === 'c1' ? 'MARIA' : 'ANA', revision: 3,
      primary_phone: client === 'c1' ? '31999999999' : '11988887777', items: [{ id: 'primary', label: 'Cadastro', client_id: client, phone: client === 'c1' ? '5531999999999' : '5511988887777' }] }));
    billing.record.and.callFake((order, input) => of({ id: input.request_id, order_id: order, source: input.source, recorded_at: '2026-12-19T18:00:00.000000000Z',
      created_by: 'admin', row_count: input.rows.length, total_cents: input.rows.reduce((sum, row) => sum + row.amount_cents, 0), phone: input.phone, recipient_client_id: input.recipient_client_id }));
    await TestBed.configureTestingModule({ imports: [CommonModule, FormsModule], declarations: [ManualBillingComponent],
      providers: [{ provide: ManualOrderCompleteService, useValue: api }, { provide: ManualBillingService, useValue: billing }] }).compileComponents();
    fixture = TestBed.createComponent(ManualBillingComponent); component = fixture.componentInstance; fixture.detectChanges();
    component.orderId = 'o1'; component.loadOrder(); fixture.detectChanges();
  });
  it('renders all customers and sums item installments once without adding Custo twice', () => {
    expect(component.count).toBe(5); const rows = component.pageRows;
    component.toggle(rows[0], true); component.toggle(rows[3], true); component.pix = '12.345.678/0001-99'; component.updateMessage(); fixture.detectChanges();
    expect(component.totalCents).toBe(7701); expect(component.selectedClient).toBe('ANA'); expect(component.message).toContain('Oieeee, ANA');
    expect(component.message).toContain('Resumo da compra — Maria'); expect(component.message).toContain('Resumo da compra — Ana');
    expect(component.message).toContain('• 001 / AZUL / P — R$ 40,01');
    expect(component.message.replace(/\s/g, '')).toContain('Totalgeral:R$77,01'); expect(component.message).toContain(component.pix);
    expect(fixture.nativeElement.querySelectorAll('tbody tr.selected').length).toBe(2);
  });
  it('restores the latest remaining customer on deselection and never counts a row twice', () => {
    const rows = component.pageRows; component.toggle(rows[0], true); component.toggle(rows[3], true); component.toggle(rows[3], true);
    expect(component.selected.size).toBe(2); component.toggle(rows[3], false); expect(component.selectedClient).toBe('MARIA'); expect(component.totalCents).toBe(4001);
    component.clearSelection(); expect(component.message).toBe(''); expect(component.totalCents).toBe(0);
  });
  it('keeps hidden selections through customer, installment and date filters', () => {
    component.toggle(component.pageRows[0], true); component.clientFilter = 'ana'; component.numberFilter = '2'; component.dueFrom = '2027-01-01'; component.dueTo = '2027-01-31'; component.applyFilters();
    expect(component.pageRows.length).toBe(1); expect(component.pageRows[0].client).toBe('ANA'); expect(component.selected.size).toBe(1);
    component.togglePage(true); expect(component.selected.size).toBe(2); expect(component.totalCents).toBe(7701);
    component.clearFilters(); expect(component.count).toBe(5); expect(component.selected.size).toBe(2);
  });
  it('preserves selections across pages and clears them when changing orders', () => {
    const data = completeOrderFixture(); data.documents[0].items = Array.from({ length: 40 }, (_, i) => ({ ...data.items[0], id: `unit${i}` }));
    data.documents[0].total_sale_price_cents *= 40; data.documents[0].installment_schedule!.forEach(row => row.amount_cents *= 40);
    api.load.and.returnValue(of(data)); component.loadOrder(); component.toggle(component.pageRows[0], true); component.showPage(1);
    expect(component.selected.size).toBe(1); expect(component.pageRows.length).toBe(22); component.togglePage(true);
    expect(component.selected.size).toBe(23); component.showPage(0); expect(component.selected.has(component.pageRows[0].key)).toBeTrue();
    component.orderId = ''; component.loadOrder(); expect(component.selected.size).toBe(0); expect(component.pageRows).toEqual([]);
  });
  it('cancels an old order request so it cannot replace a newly selected order', () => {
    const pending = new Subject<CompleteManualOrder>(); api.load.and.returnValue(pending); component.loadOrder();
    component.orderId = ''; component.loadOrder(); pending.next(completeOrderFixture());
    expect(component.snapshot).toBeUndefined(); expect(component.pageRows).toEqual([]); expect(component.loading).toBeFalse();
  });
  it('uses São Paulo dates for today and follows the actual selected installment number', () => {
    const source = billingSource(completeOrderFixture()), first = source.rowAt(0), second = source.rowAt(1);
    const today = billingMessage([first], '', undefined, new Date('2026-12-20T01:00:00Z'));
    expect(today).toContain('hoje vence a 1ª');
    expect(billingMessage([second], 'PIX', undefined, new Date('2027-01-19T15:00:00Z'))).toContain('hoje vence a 2ª');
    expect(billingMessage([first, second], 'PIX', undefined, new Date('2026-12-19T15:00:00Z'))).not.toContain('hoje vence');
  });
  it('keeps repeated product units separate and reconciles all cent values', () => {
    const source = billingSource(completeOrderFixture());
    const rows = Array.from({ length: source.length }, (_, index) => source.rowAt(index));
    expect(new Set(rows.map(row => row.key)).size).toBe(5); expect(billingTotal(rows)).toBe(19401);
    expect(rows[0].amountCents).toBe(4001); expect(rows[1].amountCents).toBe(4000);
  });
  it('substitutes editable templates literally without recursively substituting client or PIX text', () => {
    const row = billingSource(completeOrderFixture()).rowAt(0); row.client = '{{total}}';
    expect(billingMessage([row], '{{cliente}}', '{{cliente}} / {{pix}}')).toBe('{{total}} / {{cliente}}');
  });
  it('updates the preview immediately when the item checkbox is toggled without changing selection or amounts', async () => {
    component.toggle(component.pageRows[0], true); component.pix = 'chave-pix'; component.updateMessage();
    fixture.detectChanges(); await fixture.whenStable();
    const checkbox = fixture.nativeElement.querySelector('.checkbox-label input') as HTMLInputElement;
    expect(checkbox.checked).toBeTrue(); expect(component.message).toContain('Itens da compra');
    checkbox.click(); fixture.detectChanges(); await fixture.whenStable();
    expect(component.includeItems).toBeFalse(); expect(component.message).not.toContain('Itens da compra');
    expect(component.message).not.toContain('• 001'); expect(component.message).toContain('💳 1ª parcela');
    expect(component.message).toContain('📅 Vencimento:'); expect(component.message).toContain('💰 Total a pagar: R$ 40,01');
    expect(component.message).toContain('chave-pix'); expect(component.totalCents).toBe(4001); expect(component.selected.size).toBe(1);
    expect((fixture.nativeElement.querySelector('.preview') as HTMLTextAreaElement).value).toBe(component.message);
    checkbox.click(); fixture.detectChanges(); await fixture.whenStable(); expect(component.message).toContain('Itens da compra');
  });
  it('removes a customer block and the general total as soon as that customer is deselected', () => {
    const first = component.pageRows[0], other = component.pageRows[3];
    component.toggle(first, true); component.toggle(other, true);
    expect(component.message).toContain('Total geral: R$ 77,01'); expect(component.message).toContain('Resumo da compra — Ana');
    component.toggle(other, false);
    expect(component.message).not.toContain('Resumo da compra — Ana'); expect(component.message).not.toContain('Total geral');
    expect(component.message).toContain('Total a pagar: R$ 40,01');
    component.toggle(first, false); expect(component.message).toBe('');
  });
  it('fills saved PIX keys, allows editing and saves new keys only on the explicit action', () => {
    const key = { id: 'k1', label: 'Loja', kind: 'pix' as const, value: 'pix-original' };
    component.pixKeys = [key]; component.pixKeyId = key.id; component.choosePix(); expect(component.pix).toBe('pix-original');
    component.pix = 'pix-editado'; component.editPix(); expect(component.pixKeyId).toBe(''); expect(billing.saveKey).not.toHaveBeenCalled();
    component.openPixForm(); component.newPixLabel = 'Outra chave'; billing.saveKey.and.returnValue(of({ ...key, id: 'k2', value: 'pix-editado' }));
    component.savePixKey(); expect(billing.saveKey).toHaveBeenCalledWith({ label: 'Outra chave', kind: 'pix', value: 'pix-editado' });
    expect(component.pixKeyId).toBe('k2'); expect(component.showPixForm).toBeFalse();
  });
  it('prefills client phones, offers multiple clients and preserves a manually edited recipient while still selected', () => {
    const first = component.pageRows[0], other = component.pageRows[3]; component.toggle(first, true);
    expect(component.phone).toBe('5531999999999'); component.phone = '+55 31 98888-7777'; component.editPhone(); component.toggle(other, true);
    expect(component.phone).toBe('+55 31 98888-7777'); expect(component.contactOptions.length).toBe(2);
    component.contactId = component.contactOptions[1].key; component.chooseContact(); expect(component.phone).toBe('5511988887777');
    component.toggle(other, false); expect(component.phone).toBe('5531999999999');
    component.clearSelection(); expect(component.phone).toBe('');
  });
  it('saves an additional WhatsApp contact for the explicitly chosen client', () => {
    component.toggle(component.pageRows[0], true); component.toggle(component.pageRows[3], true); component.openContactForm();
    component.newContactClientId = 'c2'; component.newContactPhone = '(11) 97777-6666'; component.newContactLabel = 'Celular';
    billing.saveContact.and.returnValue(of({ client_id: 'c2', client_name: 'ANA', revision: 4, primary_phone: '11988887777',
      items: [{ id: 'new', client_id: 'c2', label: 'Celular', phone: '5511977776666' }] }));
    component.saveContact(); expect(billing.saveContact).toHaveBeenCalledWith('c2', { label: 'Celular', phone: '+5511977776666', expected_revision: 3 });
    expect(component.phone).toBe('5511977776666'); expect(component.recipientClientId).toBe('c2'); expect(component.showContactForm).toBeFalse();
  });
  it('records precisely the copied selection and message captured before awaiting the clipboard', async () => {
    component.toggle(component.pageRows[0], true); component.toggle(component.pageRows[3], true); const message = component.message;
    let finish!: () => void; spyOn(navigator.clipboard, 'writeText').and.returnValue(new Promise<void>(resolve => finish = resolve));
    const result = component.copyMessage(); component.clearSelection(); component.pix = 'changed-after-click'; finish(); await result;
    const request = billing.record.calls.mostRecent().args[1]; expect(request.rows.length).toBe(2); expect(request.message).toBe(message);
    expect(request.source).toBe('copy'); expect(request.pix).not.toBe('changed-after-click'); expect(component.records.size).toBe(2);
    expect(component.pendingAction).toBeUndefined(); expect(component.status).toContain('registro salvo');
  });
  it('does not record a failed clipboard action', async () => {
    component.toggle(component.pageRows[0], true); spyOn(navigator.clipboard, 'writeText').and.returnValue(Promise.reject(new Error('denied')));
    await component.copyMessage(); expect(billing.record).not.toHaveBeenCalled(); expect(component.records.size).toBe(0); expect(component.recording).toBeFalse();
  });
  it('keeps an immutable pending action for retry and marks rows only after server confirmation', async () => {
    component.toggle(component.pageRows[0], true); spyOn(navigator.clipboard, 'writeText').and.returnValue(Promise.resolve());
    billing.record.and.returnValue(throwError(() => ({ status: 503, error: { message: 'Temporariamente indisponível' } })));
    await component.copyMessage(); const captured = billing.record.calls.mostRecent().args[1];
    expect(component.pendingAction?.request).toBe(captured); expect(component.records.size).toBe(0);
    component.clearSelection(); component.phone = 'different';
    const ack = new Subject<BillingAction>(); billing.record.and.returnValue(ack); component.retryAction();
    expect(billing.record.calls.mostRecent().args[1]).toBe(captured); expect(component.records.size).toBe(0);
    ack.next({ id: captured.request_id, order_id: 'o1', source: 'copy', recorded_at: '2026-12-19T18:00:00.000000000Z', row_count: 1, total_cents: 4001, phone: '', recipient_client_id: 'c1', created_by: 'admin' }); ack.complete();
    expect(component.records.size).toBe(1); expect(component.pendingAction).toBeUndefined();
  });
  it('builds the WhatsApp link from the current preview and records its click without copying or sending automatically', () => {
    component.toggle(component.pageRows[0], true); component.phone = '(31) 99999-9999';
    const url = new URL(component.whatsappLink); expect(url.pathname).toBe('/5531999999999'); expect(url.searchParams.get('text')).toBe(component.message);
    const event = new MouseEvent('click', { cancelable: true }); component.openWhatsApp(event);
    expect(event.defaultPrevented).toBeFalse(); expect(billing.record.calls.mostRecent().args[1].source).toBe('whatsapp');
    component.phone = 'invalid'; const invalid = new MouseEvent('click', { cancelable: true }); component.openWhatsApp(invalid); expect(invalid.defaultPrevented).toBeTrue();
  });
  it('shows persisted dates and sources and retains the newer action when an older query finishes later', async () => {
    const row = component.pageRows[0];
    billing.records.and.returnValue(of([{ order_id: 'o1', client_id: row.clientId, item_id: row.itemId, installment: row.number, amount_cents: row.amountCents, due_date: row.dueDate,
      event_id: 'new', recorded_at: '2026-12-19T18:00:00.000000000Z', source: 'whatsapp', created_by: 'admin' }]));
    component.loadRecords(); fixture.detectChanges(); expect(fixture.nativeElement.textContent).toContain('19/12/2026 15:00:00');
    const existing = component.records.get(row.key)!;
    billing.records.and.returnValue(of([{ ...existing, event_id: 'old', source: 'copy', recorded_at: '2026-12-18T18:00:00.000000000Z' }])); component.loadRecords();
    expect(component.records.get(row.key)?.event_id).toBe('new');
  });
  it('preserves the WhatsApp anchor destination during recording and prevents a second action', () => {
    component.toggle(component.pageRows[0], true); fixture.detectChanges(); const link = component.whatsappLink;
    billing.record.and.returnValue(new Subject<BillingAction>());
    component.openWhatsApp(new MouseEvent('click', { cancelable: true })); fixture.detectChanges();
    expect((fixture.nativeElement.querySelector('.whatsapp-button') as HTMLAnchorElement).getAttribute('href')).toBe(link);
    const second = new MouseEvent('click', { cancelable: true }); component.openWhatsApp(second);
    expect(second.defaultPrevented).toBeTrue(); expect(billing.record.calls.count()).toBe(1);
  });
  it('keeps a historical unit record visible after its customer is merged into another customer', () => {
    const snapshot = completeOrderFixture(), item = snapshot.items[0]; const oldClient = item.client_id;
    item.client_id = 'merged-client'; snapshot.documents[0].client_id = 'merged-client';
    api.load.and.returnValue(of(snapshot));
    billing.records.and.returnValue(of([{ order_id: 'o1', client_id: oldClient, item_id: item.id, installment: 1, amount_cents: 4001, due_date: '2026-12-19',
      event_id: 'old-action', recorded_at: '2026-12-19T18:00:00.000000000Z', source: 'copy', created_by: 'admin' }]));
    component.loadOrder(); expect(component.records.get(component.pageRows[0].key)?.event_id).toBe('old-action');
  });
  it('shows a rejected stale record without trapping the user in retries that cannot succeed', async () => {
    component.toggle(component.pageRows[0], true); spyOn(navigator.clipboard, 'writeText').and.returnValue(Promise.resolve());
    billing.record.and.returnValue(throwError(() => ({ status: 409, error: { message: 'Pedido alterado' } })));
    await component.copyMessage(); expect(component.pendingAction).toBeUndefined(); expect(component.actionError).toContain('registro foi recusado');
    expect(component.records.size).toBe(0); expect(component.recording).toBeFalse();
  });
  it('keeps the country prefix of saved international contacts when filling and saving the editable field', () => {
    billing.contacts.and.returnValue(of({ client_id: 'c1', client_name: 'MARIA', revision: 3, primary_phone: '+1 202 555 0100',
      items: [{ id: 'us', label: 'Internacional', client_id: 'c1', phone: '12025550100' }] }));
    component.toggle(component.pageRows[0], true); expect(component.phone).toBe('+12025550100');
    expect(new URL(component.whatsappLink).pathname).toBe('/12025550100');
    component.openContactForm(); billing.saveContact.and.returnValue(of(component.contacts.get('c1')!)); component.saveContact();
    expect(billing.saveContact.calls.mostRecent().args[1].phone).toBe('+12025550100');
    expect(new URL(component.whatsappLink).pathname).toBe('/12025550100');
  });
});

describe('Grouped billing summaries', () => {
  const now = new Date('2026-12-19T15:00:00Z');
  function exampleRows(): BillingRow[] {
    const base = billingSource(completeOrderFixture()).rowAt(0);
    return [
      { code: '47306', color: 'AB2615', size: '2', amountCents: 1536 },
      { code: '45385', color: '191763', size: '1', amountCents: 1955 },
      { code: '47310', color: '185841', size: '1', amountCents: 1629 },
      { code: '47310', color: '144123', size: '2', amountCents: 1628 }
    ].map((item, index) => ({ ...base, ...item, key: `row${index}`, itemId: `item${index}`, clientId: 'claudiane', client: 'CLAUDIANE', dueDate: '2026-12-20' }));
  }
  it('matches the requested single-client summary exactly, without repeated names or an extra grand total', () => {
    expect(billingSummary(exampleRows(), true, now)).toBe(`🛍️ Resumo da compra — Claudiane

📅 Vencimento: 20/12/2026 Amanhã
💳 1ª parcela

Itens da compra
• 47306 / AB2615 / 2 — R$ 15,36
• 45385 / 191763 / 1 — R$ 19,55
• 47310 / 185841 / 1 — R$ 16,29
• 47310 / 144123 / 2 — R$ 16,28

━━━━━━━━━━━━━━
💰 Total a pagar: R$ 67,48`);
  });
  it('sorts installments numerically, repeats a changed due date and totals all selected installments for the customer', () => {
    const rows = exampleRows(), next = { ...rows[0], key: 'second', itemId: 'other', number: 2, code: '47307', color: 'AB2617', amountCents: 1136, dueDate: '2027-01-20' };
    const summary = billingSummary([next, ...rows], true, now);
    expect(summary.indexOf('💳 1ª parcela')).toBeLessThan(summary.indexOf('💳 2ª parcela'));
    expect(summary).toContain('📅 Vencimento: 20/01/2027 Em 32 dias\n💳 2ª parcela');
    expect(summary).toContain('• 47307 / AB2617 / 2 — R$ 11,36'); expect(summary).toContain('Total a pagar: R$ 78,84');
    expect(summary.match(/Resumo da compra/g)?.length).toBe(1); expect(summary).not.toContain('Total geral');
  });
  it('does not repeat the same due date for consecutive installments with a shared date', () => {
    const rows = exampleRows(), second = { ...rows[0], key: 'second', number: 2 };
    const summary = billingSummary([rows[0], second], true, now);
    expect(summary.match(/📅 Vencimento/g)?.length).toBe(1); expect(summary).toContain('💳 2ª parcela');
  });
  it('keeps customers with identical names separate by ID and adds a grand total only for multiple customers', () => {
    const rows = exampleRows(), other = { ...rows[0], key: 'other', clientId: 'another-claudiane', amountCents: 1136 };
    const summary = billingSummary([...rows, other], true, now);
    expect(summary.match(/Resumo da compra — Claudiane/g)?.length).toBe(2);
    expect(summary).toContain('Total a pagar: R$ 67,48'); expect(summary).toContain('Total a pagar: R$ 11,36');
    expect(summary.match(/Total geral/g)?.length).toBe(1); expect(summary).toContain('Total geral: R$ 78,84');
  });
  it('separates two due dates for the same customer and installment without merging repeated units', () => {
    const first = exampleRows()[0], other = { ...first, key: 'other-unit', itemId: 'other-unit', dueDate: '2026-12-21' };
    const summary = billingSummary([other, first], true, now);
    expect(summary.match(/💳 1ª parcela/g)?.length).toBe(2);
    expect(summary.indexOf('20/12/2026')).toBeLessThan(summary.indexOf('21/12/2026'));
    expect(summary.match(/• 47306 \/ AB2615 \/ 2 — R\$ 15,36/g)?.length).toBe(2);
    expect(summary).toContain('Total a pagar: R$ 30,72');
  });
  it('hides item details while retaining all customer headers, installments, dates and totals', () => {
    const rows = exampleRows(), other = { ...rows[0], key: 'ana', clientId: 'ana', client: 'ANA', number: 2, amountCents: 1136 };
    const summary = billingSummary([...rows, other], false, now);
    expect(summary).not.toContain('Itens da compra'); expect(summary).not.toContain('47306');
    expect(summary).toContain('Resumo da compra — Claudiane'); expect(summary).toContain('Resumo da compra — Ana');
    expect(summary).toContain('💳 1ª parcela'); expect(summary).toContain('💳 2ª parcela');
    expect(summary).toContain('20/12/2026 Amanhã'); expect(summary).toContain('Total a pagar: R$ 67,48'); expect(summary).toContain('Total geral: R$ 78,84');
  });
  it('labels today, tomorrow and overdue dates by the São Paulo calendar across month and year boundaries', () => {
    const row = exampleRows()[0];
    expect(billingSummary([{ ...row, dueDate: '2026-12-19' }], true, new Date('2026-12-20T01:00:00Z'))).toContain('19/12/2026 Hoje');
    expect(billingSummary([{ ...row, dueDate: '2027-01-01' }], true, new Date('2026-12-31T15:00:00Z'))).toContain('01/01/2027 Amanhã');
    expect(billingSummary([{ ...row, dueDate: '2028-03-01' }], true, new Date('2028-02-29T15:00:00Z'))).toContain('01/03/2028 Amanhã');
    expect(billingSummary([{ ...row, dueDate: '2026-12-18' }], true, now)).toContain('18/12/2026 Vencido há 1 dia');
    expect(billingSummary([{ ...row, dueDate: '2026-12-17' }], true, now)).toContain('17/12/2026 Vencido há 2 dias');
  });
  it('handles missing dates and zero values without dropping selected rows', () => {
    const row = { ...exampleRows()[0], dueDate: '', amountCents: 0 };
    const summary = billingSummary([row], true, now);
    expect(summary).toContain('📅 Vencimento: Sem vencimento definido'); expect(summary).toContain('• 47306 / AB2615 / 2 — R$ 0,00');
    expect(summary).toContain('Total a pagar: R$ 0,00'); expect(billingSummary([], true, now)).toBe('');
  });
  it('uses the new summary placeholder once in the default template and preserves PIX and the latest greeting', () => {
    const rows = exampleRows(), other = { ...rows[0], key: 'ana', clientId: 'ana', client: 'ANA', amountCents: 1136 };
    const message = billingMessage([...rows, other], 'chave-pix', BILLING_TEMPLATE, now);
    expect(message).toContain('🌸 Oieeee, ANA!'); expect(message).toContain('👉 chave-pix'); expect(message).toContain('Obrigada sempre pelo carinho');
    expect(message.match(/Total a pagar/g)?.length).toBe(2); expect(message.match(/Total geral/g)?.length).toBe(1);
    expect(message).not.toContain('🛍️ Detalhamento'); expect(message).not.toContain('💰 Valor total');
    expect(billingMessage(rows, 'pix', '{{resumo}}', now)).toBe(billingMessage(rows, 'pix', '{{itens}}', now));
  });
});
