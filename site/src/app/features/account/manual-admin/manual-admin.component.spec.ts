import { ComponentFixture, fakeAsync, flushMicrotasks, TestBed, tick } from '@angular/core/testing';
import { FormsModule } from '@angular/forms';
import { CommonModule } from '@angular/common';
import { ActivatedRoute } from '@angular/router';
import { MatDialog } from '@angular/material/dialog';
import { of, Subject, throwError } from 'rxjs';
import { ManualAdminComponent } from './manual-admin.component';
import { ManualOrdersService, ManualRecord } from '../../../core/services/manual-orders.service';
import { ProductService } from '../../../core/services/product.service';
import { ManualItemDialogData } from './manual-item-edit-dialog.component';
import { WebSpreadsheetComponent } from '../../../shared/components/web-spreadsheet/web-spreadsheet.component';
import { CustomerMergeDialogComponent } from './customer-merge-dialog.component';
import { ManualItemCreateDialogComponent } from './manual-item-create-dialog.component';
import { spreadsheetRowCount } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';

describe('ManualAdminComponent', () => {
  let component: ManualAdminComponent;
  let fixture: ComponentFixture<ManualAdminComponent>;
  let api: jasmine.SpyObj<ManualOrdersService>;
  let dialog: jasmine.SpyObj<MatDialog>;
  beforeEach(async () => {
    api = jasmine.createSpyObj<ManualOrdersService>('ManualOrdersService', ['request', 'allClientItems']);
    api.request.and.returnValue(of({ items: [], next_cursor: '' }));
    dialog = jasmine.createSpyObj<MatDialog>('MatDialog', ['open']);
    dialog.open.and.returnValue({ afterClosed: () => of(undefined) } as any);
    await TestBed.configureTestingModule({
      declarations: [ManualAdminComponent, WebSpreadsheetComponent], imports: [CommonModule, FormsModule],
      providers: [
        { provide: ManualOrdersService, useValue: api },
        { provide: MatDialog, useValue: dialog },
        { provide: ActivatedRoute, useValue: { data: of({ view: 'customers-manual' }) } },
        { provide: ProductService, useValue: { getBrands: () => of([]), getCollections: () => of([]) } }
      ]
    }).compileComponents();
    fixture = TestBed.createComponent(ManualAdminComponent); component = fixture.componentInstance;
    fixture.detectChanges();
  });
  it('renders the draft editor with address, neighborhood and telephone', () => {
    component.openCustomer(); fixture.detectChanges();
    const text = fixture.nativeElement.textContent;
    expect(text).toContain('Clientes manuais'); expect(text).toContain('Bairro');
    expect(text).toContain('Telefone / WhatsApp'); expect(text).toContain('Logradouro');
    expect(component.customer?.status).toBe('draft');
  });
  it('selects customers independently from item exports and retains selection across filters and pagination', () => {
    const first = { id: 'c1', name: 'MARIA' } as ManualRecord, second = { id: 'c2', name: 'ANA' } as ManualRecord;
    component.rows = [first]; fixture.detectChanges();
    const checkbox = fixture.nativeElement.querySelector('.customer-checkbox') as HTMLInputElement; checkbox.click(); fixture.detectChanges();
    expect(component.selectedCustomerCount).toBe(1); expect(component.exportSelectionCount).toBe(0);
    component.filters['name'] = 'ANA'; component.load(); component.rows = [second]; component.toggleLoadedCustomers(true);
    expect(component.selectedCustomerCount).toBe(2); expect(component.isCustomerSelected(first)).toBeTrue();
    component.toggleLoadedCustomers(false); expect(component.selectedCustomerCount).toBe(1); expect(component.isCustomerSelected(first)).toBeTrue();
    component.clearCustomerSelection(); expect(component.selectedCustomerCount).toBe(0);
  });
  it('enables adding for one customer and merging for two and supplies their identities to separate dialogs', () => {
    const first = { id: 'c1', name: 'MARIA' } as ManualRecord, second = { id: 'c2', name: 'ANA' } as ManualRecord;
    component.mergeCustomers(); component.addCustomerItem(); expect(dialog.open).not.toHaveBeenCalled();
    component.toggleCustomer(first, true); component.addCustomerItem();
    expect(dialog.open).toHaveBeenCalledWith(ManualItemCreateDialogComponent, jasmine.objectContaining({ data: { client: first, orderId: '' } }));
    dialog.open.calls.reset(); component.toggleCustomer(second, true); component.addCustomerItem(); expect(dialog.open).not.toHaveBeenCalled();
    component.mergeCustomers(); expect(dialog.open).toHaveBeenCalledWith(CustomerMergeDialogComponent, jasmine.objectContaining({ data: { clients: [first, second], operationId: undefined } }));
  });
  it('prevents selecting customers in a pending merge and exposes a resumable operation', () => {
    const locked = { id: 'c1', name: 'MARIA', merge_operation_id: 'job1' } as ManualRecord;
    component.rows = [locked]; component.toggleLoadedCustomers(true); expect(component.selectedCustomerCount).toBe(0);
    fixture.detectChanges(); expect(fixture.nativeElement.textContent).toContain('Retomar unificação');
    component.mergeCustomers('job1'); expect(dialog.open).toHaveBeenCalledWith(CustomerMergeDialogComponent, jasmine.objectContaining({ data: { clients: [], operationId: 'job1' } }));
  });
  it('refreshes the survivor after a completed merge and clears stale sheet and selections', () => {
    const open = spyOn(component, 'openCustomer');
    component.toggleCustomer({ id: 'c1' } as ManualRecord, true); component.toggleCustomer({ id: 'c2' } as ManualRecord, true);
    dialog.open.and.returnValue({ afterClosed: () => of({ refresh: true, completed: true, targetId: 'c1' }) } as any);
    component.mergeCustomers(); expect(open).toHaveBeenCalledWith('c1'); expect(component.selectedCustomerCount).toBe(0);
    expect(component.message).toContain('Pedidos unificados');
  });
  it('requires explicit selection of existing customers and rejects CSV errors', () => {
    component.preview = { already_imported: false,
      preview: { total_rows: 2, rows: [], clients: ['MARIA'], errors: [], repeated_rows: 1 },
      client_candidates: { MARIA: [{ id: 'c1', name: 'MARIA' } as ManualRecord] } };
    expect(component.ready).toBeFalse(); component.resolutions['MARIA'] = 'c1';
    expect(component.ready).toBeTrue(); component.preview.preview!.errors.push('Valor ausente');
    expect(component.ready).toBeFalse();
  });
  it('saves a customer through the manual endpoint without checkout data', () => {
    component.customer = { id: 'c1', name: 'MARIA', phone: '31999999999', neighborhood: 'CENTRO', status: 'draft', referral_name: 'João' } as ManualRecord;
    api.request.and.returnValue(of(component.customer)); component.saveCustomer();
    const call = api.request.calls.allArgs().find(args => args[0] === 'PATCH');
    expect(call?.[1]).toBe('/customers-manual/c1');
    expect((call?.[2] as Record<string, string>)['neighborhood']).toBe('CENTRO');
    expect((call?.[2] as Record<string, string>)['referral_name']).toBe('João');
    expect((call?.[2] as Record<string, string>)['status']).toBe('draft');
  });
  it('does not submit an invalid CSV', () => {
    api.request.calls.reset(); component.fileBody = { content_base64: 'dGVzdA==' };
    component.preview = { already_imported: false, preview: { total_rows: 1, rows: [], clients: [], errors: ['Linha 2: valor ausente'], repeated_rows: 0 } };
    component.confirmImport(); expect(api.request).not.toHaveBeenCalled();
  });
  it('shows effective cost and sale values in the customer order table', () => {
    component.customer = { id: 'c1', name: 'MARIA', status: 'draft' } as ManualRecord;
    component.clientItems = [{ order_name: 'Pedido', code: '47107', cost_price_cents: 8490,
      sale_price_cents: 11037, spread_percent: 30, price_source: 'danfe_xml', value_cents: 99900 } as ManualRecord];
    fixture.detectChanges();
    const text: string = fixture.nativeElement.textContent;
    expect(text).toContain('Preço de custo'); expect(text).toContain('Valor de venda');
    expect(text).toContain('84.90'); expect(text).toContain('110.37');
    expect(text).toContain('DANFE-XML'); expect(text).toContain('999.00'); expect(text).toContain('Valor planilha');
  });
  it('edits the spread of the chosen invoice and preserves other rows', () => {
    component.view = 'danfe';
    const invoice = { key: 'invoice1', filename: 'nota.xml', collection_key: 'collection1', spread_percent: 30 } as ManualRecord;
    const other = { key: 'invoice2', filename: 'outra.xml', spread_percent: 20 } as ManualRecord;
    component.rows = [invoice, other]; fixture.detectChanges();
    const button = Array.from(fixture.nativeElement.querySelectorAll('button'))
      .find((el: any) => el.textContent.trim() === 'Atualizar spread') as HTMLButtonElement;
    button.click(); fixture.detectChanges();
    expect(component.spreadInvoice?.key).toBe('invoice1'); expect(component.invoiceSpread).toBe(30);
    component.invoiceSpread = 50;
    api.request.calls.reset(); api.request.and.returnValue(of({ ...invoice, spread_percent: 50 }));
    component.updateInvoiceSpread(); fixture.detectChanges();
    expect(api.request).toHaveBeenCalledWith('POST', '/danfe/invoice1/spread', { spread_percent: 50 });
    expect(component.rows[0].spread_percent).toBe(50); expect(component.rows[1]).toBe(other);
    expect(component.spreadInvoice).toBeUndefined();
  });
  it('can use the latest collection spread and blocks invalid percentages', () => {
    component.spreadInvoice = { key: 'invoice1' } as ManualRecord;
    api.request.calls.reset();
    for (const percent of [-1, 10001, 1.234, null]) {
      component.invoiceSpread = percent; component.updateInvoiceSpread();
    }
    expect(api.request).not.toHaveBeenCalled();
    api.request.and.returnValue(of({ key: 'invoice1', spread_percent: 25 } as ManualRecord));
    component.updateInvoiceSpread(true);
    expect(api.request).toHaveBeenCalledWith('POST', '/danfe/invoice1/spread', {});
  });
  it('shows cost and sale columns when opening an invoice', () => {
    component.selectedInvoice = { key: 'invoice1', filename: 'nota.xml', spread_percent: 30 } as ManualRecord;
    component.detailItems = [{ cProd: '1404.47107.P.000106', qCom: '3', cost_price_cents: 8490,
      sale_price_cents: 11037, spread_percent: 30 } as ManualRecord];
    fixture.detectChanges();
    const text: string = fixture.nativeElement.textContent;
    expect(text).toContain('Preço de custo'); expect(text).toContain('Valor de venda');
    expect(text).toContain('84.90'); expect(text).toContain('110.37');
  });
  it('reprocesses the selected XML with the current collection spread and reloads its cost and sale values', () => {
    component.view = 'danfe';
    const invoice = { key: 'invoice1', filename: 'nota.xml', spread_percent: 5 } as ManualRecord;
    const other = { key: 'invoice2', filename: 'outra.xml', spread_percent: 10 } as ManualRecord;
    const updated = { ...invoice, spread_percent: 30 };
    component.rows = [invoice, other]; component.selectedInvoice = invoice;
    component.detailNext = 'old-cursor';
    component.detailItems = [{ cProd: 'produto-antigo', cost_price_cents: 8490, sale_price_cents: 8915 } as ManualRecord];
    api.request.calls.reset();
    api.request.and.returnValues(of(updated), of({ record: updated, next_cursor: '', items: [
      { cProd: '1404.47107.P.000106', cost_price_cents: 8490, sale_price_cents: 11037, spread_percent: 30 }
    ] }));
    fixture.detectChanges();
    const button = Array.from(fixture.nativeElement.querySelectorAll('button'))
      .find((el: any) => el.textContent.trim() === 'Reprocessar') as HTMLButtonElement;
    expect(button).toBeTruthy(); button.click(); fixture.detectChanges();
    expect(api.request).toHaveBeenCalledWith('POST', '/danfe/invoice1/spread', {});
    expect(api.request).toHaveBeenCalledWith('GET', '/danfe/invoice1', undefined, { cursor: '' });
    expect(component.rows[0].spread_percent).toBe(30); expect(component.rows[1]).toBe(other);
    expect(component.message).toContain('Nota reprocessada'); expect(component.detailNext).toBe('');
    const text: string = fixture.nativeElement.textContent;
    expect(text).toContain('Preço de custo'); expect(text).toContain('Valor de venda');
    expect(text).toContain('84.90'); expect(text).toContain('110.37');
    expect(text).not.toContain('produto-antigo');
  });
  it('keeps the invoice unchanged and shows an error when reprocessing fails', () => {
    const invoice = { key: 'invoice1', filename: 'nota.xml', spread_percent: 5 } as ManualRecord;
    component.rows = [invoice]; component.message = 'Sucesso anterior';
    api.request.calls.reset();
    api.request.and.returnValue(throwError(() => ({ error: { message: 'Não foi possível reprocessar.' } })));
    component.reprocessInvoice(invoice);
    expect(component.rows[0]).toBe(invoice);
    expect(component.error).toBe('Não foi possível reprocessar.');
    expect(component.message).toBe(''); expect(component.loading).toBeFalse();
    expect(api.request.calls.count()).toBe(1);
  });
  it('initializes invoice installments to three and saves the selected XML only', () => {
    component.view = 'danfe';
    const invoice = { key: 'invoice1', filename: 'nota.xml' } as ManualRecord;
    api.request.and.returnValue(of({ items: [invoice], next_cursor: '' })); component.load(); fixture.detectChanges();
    expect(component.invoiceInstallments['invoice1']).toBe(3);
    expect(fixture.nativeElement.textContent).toContain('Parcelamento padrão da nota');
    api.request.calls.reset(); component.invoiceInstallments['invoice1'] = 5;
    api.request.and.returnValue(of({ ...invoice, installments: 5 })); component.saveInvoiceInstallments(invoice);
    expect(api.request).toHaveBeenCalledWith('PATCH', '/danfe/invoice1/installments', { installments: 5 });
    expect(component.rows[0].installments).toBe(5);
  });
  it('saves installments for the customer and order without changing other orders', () => {
    component.customer = { id: 'c1', name: 'MARIA' } as ManualRecord;
    const first = { order_id: 'o1', order_name: 'Pedido 1', installments: 4 } as ManualRecord;
    const second = { order_id: 'o2', order_name: 'Pedido 2', installments: 3 } as ManualRecord;
    component.clientItems = [first, first, second]; component.clientInstallments = { o1: 4, o2: 3 };
    fixture.detectChanges(); expect(component.customerOrders.length).toBe(2);
    expect(fixture.nativeElement.textContent).toContain('Parcelamento — Pedido 1');
    api.request.calls.reset(); api.request.and.returnValues(of({}), of({ items: [first, second], next_cursor: '' }));
    component.saveClientInstallments(first);
    expect(api.request).toHaveBeenCalledWith('PATCH', '/orders-manual/o1/clients/c1/receipt-settings', { installments: 4 });
    expect(component.clientInstallments['o2']).toBe(3);
  });
  it('rejects invalid installment numbers before sending an update', () => {
    const invoice = { key: 'invoice1' } as ManualRecord;
    api.request.calls.reset();
    for (const value of [0, -1, 1.5, null, 361]) {
      component.invoiceInstallments['invoice1'] = value; component.saveInvoiceInstallments(invoice);
    }
    expect(api.request).not.toHaveBeenCalled(); expect(component.error).toContain('inteiro');
  });
  it('filters the whole order, resets pagination and keeps the applied filters when loading more', () => {
    const order = { id: 'o1', name: 'VER5' } as ManualRecord;
    api.request.and.callFake((method: string, path: string) => of(path.endsWith('/item-options') ? { sizes: ['P', 'M'] } : { record: order, items: [], next_cursor: 'next-page' }) as any);
    component.openOrder(order);
    component.itemFilters = { client: 'Maria', code: '47107', color: '106', size: 'P', checked: 'false', invoice_status: 'linked', invoice_q: '7900', cost_min: 0, cost_max: 84.90, sale_min: null, sale_max: null };
    api.request.calls.reset(); component.applyItemFilters();
    const filters = { client: 'Maria', code: '47107', color: '106', size: 'P', checked: 'false', invoice_status: 'linked', invoice_q: '7900', cost_min_cents: '0', cost_max_cents: '8490' };
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1', undefined, { ...filters, cursor: '' });
    // Editing draft controls does not mix new filters into the old cursor.
    component.itemFilters.client = 'Joana'; component.openOrder(order, true);
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1', undefined, { ...filters, cursor: 'next-page' });
    expect(component.orderSizes).toEqual(['P', 'M']);
    component.clearItemFilters(); expect(component.hasItemFilters).toBeFalse();
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1', undefined, { cursor: '' });
  });
  it('rejects invalid price ranges before requesting items', () => {
    component.selectedOrder = { id: 'o1' } as ManualRecord; api.request.calls.reset();
    for (const value of [-1, 1.234, NaN]) { component.itemFilters.cost_min = value; component.applyItemFilters(); }
    component.itemFilters.cost_min = 20; component.itemFilters.cost_max = 10; component.applyItemFilters();
    expect(api.request).not.toHaveBeenCalled(); expect(component.error).toContain('mínimo');
  });
  it('ignores late order responses after switching or closing the order', () => {
    const first = new Subject<any>(), second = new Subject<any>();
    const o1 = { id: 'o1', name: 'Primeiro' } as ManualRecord, o2 = { id: 'o2', name: 'Segundo' } as ManualRecord;
    api.request.and.callFake((method: string, path: string) => path.endsWith('/item-options') ? of({ sizes: [] }) as any : path.endsWith('/o1') ? first : second);
    component.openOrder(o1); component.itemFilters.client = 'Maria'; component.openOrder(o2);
    second.next({ record: o2, items: [{ id: 'item2' }], next_cursor: '' });
    first.next({ record: o1, items: [{ id: 'item1' }], next_cursor: 'old' });
    first.error({ error: { message: 'Erro da consulta antiga' } });
    expect(component.selectedOrder?.id).toBe('o2'); expect(component.detailItems[0].id).toBe('item2');
    expect(component.error).toBe('');
    expect(component.itemFilters.client).toBe('');
    component.closeOrder(); second.next({ record: o2, items: [], next_cursor: '' });
    expect(component.selectedOrder).toBeUndefined();
    first.complete(); second.complete();
  });
  it('edits a copy of one item, preserves filters and refreshes after saving', () => {
    const order = { id: 'o1', name: 'Pedido' } as ManualRecord;
    const item = { id: 'i1', order_id: 'o1', client_id: 'c1', code: '47107', color: '106', size: 'P' } as ManualRecord;
    api.request.and.callFake((method: string, path: string) => of(path.endsWith('/item-options') ? { sizes: ['P'] } : { record: order, items: [item], next_cursor: '' }) as any);
    component.openOrder(order); component.itemFilters.code = '47107'; component.applyItemFilters();
    dialog.open.and.returnValue({ afterClosed: () => of({ saved: true }) } as any);
    api.request.calls.reset(); component.editItem(item);
    const data = dialog.open.calls.mostRecent().args[1]!.data as ManualItemDialogData;
    expect(data.item).not.toBe(item); expect(data.item.id).toBe('i1');
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1', undefined, { code: '47107', cursor: '' });
    expect(component.message).toContain('Item atualizado');
    dialog.open.calls.reset(); component.editItem({ ...item, bipado: true });
    component.editItem({ ...item, reservation_id: 'active' }); expect(dialog.open).not.toHaveBeenCalled();
  });
  it('shows an empty state and edit actions in the opened order only', () => {
    component.selectedOrder = { id: 'o1', name: 'VER5' } as ManualRecord;
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('form[aria-label="Filtrar itens do pedido"]')).toBeTruthy();
    expect(fixture.nativeElement.textContent).toContain('Este pedido ainda não tem itens.');
    component.detailItems = [{ client_name: 'Maria', code: '47107', color: '106', size: 'P' } as ManualRecord]; fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('Editar item');
  });
  it('previews the CSV base including zero without changing the original cost', () => {
    const item = { id: 'i1', order_id: 'o1', value_cents: 8000, cost_price_cents: 10000, spread_percent: 30 } as ManualRecord;
    expect(component.previewSale(item)).toBe(13000);
    component.togglePricing(item, true);
    expect(component.previewSale(item)).toBe(10400); expect(component.pricingDraftCount).toBe(1);
    expect(item.cost_price_cents).toBe(10000);
    item.value_cents = 0; expect(component.previewSale(item)).toBe(0);
    component.togglePricing(item, false); expect(component.pricingDraftCount).toBe(0);
    expect(component.previewSale(item)).toBe(13000);
  });
  it('preserves the sale adjustment from Conferencias Manual when previewing a CSV base change', () => {
    const item = { id: 'i1', order_id: 'o1', cost_price_cents: 1000, value_cents: 2000, spread_percent: 30, sale_price_cents: 0, manual_sale: true, use_csv_price: false } as ManualRecord;
    expect(component.previewSale(item)).toBe(0);
    component.togglePricing(item, true); expect(component.previewSale(item)).toBe(0);
    item.sale_price_cents = 2500; expect(component.previewSale(item)).toBe(2500);
  });
  it('marks all filtered units including unloaded pages and saves versioned batches', () => {
    component.customer = { id: 'c1' } as ManualRecord;
    const items = Array.from({ length: 101 }, (_, index) => ({ id: `i${index}`, order_id: 'o1', revision: index, use_csv_price: false } as ManualRecord));
    component.clientItems = items.slice(0, 2);
    api.allClientItems.and.returnValue(of(items));
    component.toggleAllPricing(true);
    expect(component.pricingDraftCount).toBe(101); expect(component.bulkPricingChoice).toBeTrue();
    api.request.calls.reset();
    api.request.and.callFake((method: string, path: string, body?: any) => of(method === 'PATCH'
      ? { items: body.items.map((item: any) => ({ ...item, order_id: 'o1', revision: item.expected_revision + 1 })) }
      : { items: [], next_cursor: '' }) as any);
    component.savePricing();
    const calls = api.request.calls.allArgs().filter(args => args[0] === 'PATCH');
    expect(calls.length).toBe(2); expect(calls[0][1]).toBe('/orders-manual/o1/clients/c1/pricing');
    expect((calls[0][2] as any).items.length).toBe(90); expect((calls[1][2] as any).items.length).toBe(11);
    expect((calls[1][2] as any).items[0]).toEqual({ id: 'i90', expected_revision: 90, use_csv_price: true });
    expect(component.pricingDraftCount).toBe(0);
  });
  it('retains only unsaved choices and reports partial failure when a later batch conflicts', () => {
    component.customer = { id: 'c1' } as ManualRecord;
    const items = Array.from({ length: 91 }, (_, index) => ({ id: `i${index}`, order_id: 'o1' } as ManualRecord));
    items.forEach(item => component.togglePricing(item, true));
    let batches = 0;
    api.request.and.callFake(() => (++batches === 1 ? of({ items: [] }) : throwError(() => ({ error: { message: 'item alterado' } }))) as any);
    component.savePricing();
    expect(component.pricingDraftCount).toBe(1); expect(component.message).toContain('90 item(ns) salvos');
    expect(component.error).toBe('item alterado'); expect(component.loading).toBeFalse();
  });
  it('sends client filters to the API and prevents losing unsaved choices', () => {
    component.customer = { id: 'c1' } as ManualRecord;
    component.clientFilters = { order_id: 'o1', checked: 'true', use_csv_price: 'true', code: ' 47107 ' };
    api.request.calls.reset(); component.applyClientFilters();
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/clients/c1/orders', undefined,
      { order_id: 'o1', checked: 'true', use_csv_price: 'true', code: '47107', cursor: '' });
    api.request.calls.reset(); component.togglePricing({ id: 'i1', order_id: 'o1' } as ManualRecord, true);
    component.applyClientFilters(); component.exportClientOrder();
    expect(api.request).not.toHaveBeenCalled(); expect(component.error).toContain('Salve ou descarte');
  });
  it('ignores late responses when switching or closing a customer', () => {
    const old = new Subject<any>();
    api.request.and.callFake((method: string, path: string) => path === '/customers-manual/old'
      ? old : of(path === '/customers-manual/new' ? { id: 'new', name: 'Novo' } : { items: [], orders: [], next_cursor: '' }) as any);
    component.openCustomer('old'); component.openCustomer('new');
    old.next({ id: 'old', name: 'Antigo' });
    expect(component.customer?.id).toBe('new');
    component.closeCustomer(); old.next({ id: 'old' }); old.complete();
    expect(component.customer).toBeUndefined();
  });
  it('exports all complete customer orders by default without requiring Filtrar', fakeAsync(() => {
    component.customer = { id: 'c1', name: 'MARIA' } as ManualRecord;
    component.exportFormat = 'csv';
    spyOn(URL, 'createObjectURL').and.returnValue('blob:test'); spyOn(URL, 'revokeObjectURL');
    const download = spyOn(HTMLAnchorElement.prototype, 'click');
    api.request.calls.reset();
    api.request.and.callFake((method: string, path: string) => of(path.endsWith('/order-options')
      ? { orders: [{ order_id: 'o1' }, { order_id: 'o2' }] }
      : { customer_name: 'MARIA', neighborhood: 'Centro', order_name: path.includes('/o1/') ? 'VERÃO' : 'INVERNO',
          order_id: path.includes('/o1/') ? 'o1' : 'o2', items: [{ code: '001', sale_price_cents: 1000 }],
          installments: 3, total_sale_price_cents: 1000, created_at: '2026-12-09T12:00:00Z' }) as any);
    component.exportClientOrder(); flushMicrotasks(); tick(1000);
    expect(download).toHaveBeenCalledTimes(1); expect(component.error).toBe('');
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1/clients/c1/document', undefined, {});
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o2/clients/c1/document', undefined, {});
  }));
  it('exports a chosen complete order without requiring filters to be applied', fakeAsync(() => {
    component.customer = { id: 'c1' } as ManualRecord; component.clientFilters['order_id'] = 'o2'; component.exportFormat = 'csv';
    spyOn(URL, 'createObjectURL').and.returnValue('blob:test'); spyOn(URL, 'revokeObjectURL'); spyOn(HTMLAnchorElement.prototype, 'click');
    api.request.calls.reset(); api.request.and.returnValue(of({ customer_name: 'MARIA', neighborhood: '', order_name: 'PEDIDO', order_id: 'o2',
      items: [{ code: '001', sale_price_cents: 100 }], installments: 3, total_sale_price_cents: 100, created_at: '2026-12-09T12:00:00Z' }));
    component.exportClientOrder(); flushMicrotasks(); tick(1000);
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o2/clients/c1/document', undefined, {});
    expect(component.error).toBe('');
  }));
  it('keeps customer list filters through pagination and clears them explicitly', () => {
    component.filters = { name: ' José ', phone: '(11) 9999', city: 'São Paulo', neighborhood: 'Centro', state: 'SP', status: 'complete' };
    api.request.calls.reset(); component.load(); component.next = 'next'; component.filters['name'] = 'Outro'; component.load(true);
    expect(api.request).toHaveBeenCalledWith('GET', '/customers-manual', undefined, { name: 'José', phone: '(11) 9999', city: 'São Paulo', neighborhood: 'Centro', state: 'SP', status: 'complete', cursor: 'next' });
    component.clearListFilters();
    expect(component.filters['q']).toBe(''); expect(component.filters['name']).toBeUndefined();
  });
  it('selects a row through the first column without changing price or checking state', () => {
    const item = { id: 'i1', order_id: 'o1', client_id: 'c1', code: '001', color: '106', size: 'P', bipado: true, use_csv_price: false, sale_price_cents: 1300 } as ManualRecord;
    component.customer = { id: 'c1', name: 'MARIA' } as ManualRecord; component.clientItems = [item]; fixture.detectChanges();
    const checkbox = fixture.nativeElement.querySelector('.client-orders-table tbody tr td:first-child input') as HTMLInputElement;
    checkbox.click(); fixture.detectChanges();
    expect(component.exportSelectionCount).toBe(1); expect(component.isExportSelected(item)).toBeTrue();
    expect(component.pricingDraftCount).toBe(0); expect(item.use_csv_price).toBeFalse(); expect(item.bipado).toBeTrue();
    expect(item.sale_price_cents).toBe(1300);
  });
  it('retains distinct repeated units across filters and pagination and clears on customer change', () => {
    component.customer = { id: 'c1' } as ManualRecord;
    const first = { id: 'i1', order_id: 'o1', code: '001' } as ManualRecord;
    const second = { ...first, id: 'i2' } as ManualRecord;
    component.toggleExportItem(first, true); component.toggleExportItem(second, true);
    api.request.and.returnValue(of({ items: [], next_cursor: 'next' }));
    component.clientFilters['code'] = 'other'; component.applyClientFilters();
    expect(component.exportSelectionCount).toBe(2); expect(component.exportSelectionHiddenCount).toBe(2);
    api.request.and.returnValue(of({ items: [second], next_cursor: '' })); component.loadClientOrders(true);
    expect(component.isExportSelected(second)).toBeTrue(); expect(component.exportSelectionHiddenCount).toBe(1);
    component.openCustomer(); expect(component.exportSelectionCount).toBe(0);
    component.toggleExportItem(first, true); component.closeCustomer(); expect(component.exportSelectionCount).toBe(0);
  });
  it('marks all filtered pages for export without touching selections outside those filters', () => {
    component.customer = { id: 'c1' } as ManualRecord;
    const outside = { id: 'outside', order_id: 'o2' } as ManualRecord;
    const items = Array.from({ length: 101 }, (_, index) => ({ id: `i${index}`, order_id: 'o1' } as ManualRecord));
    component.clientItems = items.slice(0, 2); component.toggleExportItem(outside, true);
    api.allClientItems.and.returnValue(of(items)); component.toggleAllExportItems(true);
    expect(component.exportSelectionCount).toBe(102); expect(component.exportAllSelected).toBeTrue();
    expect(component.exportSelectionHiddenCount).toBe(100); expect(component.pricingDraftCount).toBe(0);
    component.toggleAllExportItems(false); expect(component.exportSelectionCount).toBe(1); expect(component.isExportSelected(outside)).toBeTrue();
    component.clearExportSelection(); expect(component.exportSelectionCount).toBe(0);
  });
  it('does not export the full order when the selected scope is empty', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportScope = 'selected';
    api.request.calls.reset(); component.exportClientOrder();
    expect(api.request).not.toHaveBeenCalled(); expect(component.error).toContain('primeira coluna');
  });
  it('posts only the selected unit identities grouped by order, including hidden selections', fakeAsync(() => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportScope = 'selected'; component.exportFormat = 'csv';
    const first = { id: 'i1', order_id: 'o1', code: '001' } as ManualRecord;
    const second = { id: 'i2', order_id: 'o2', code: '001' } as ManualRecord;
    component.toggleExportItem(first, true); component.toggleExportItem(second, true);
    component.clientFilters['order_id'] = 'different-order'; component.clientItems = [];
    spyOn(URL, 'createObjectURL').and.returnValue('blob:test'); spyOn(URL, 'revokeObjectURL');
    const download = spyOn(HTMLAnchorElement.prototype, 'click');
    api.request.calls.reset(); api.request.and.callFake((method: string, path: string) => of({ customer_name: 'MARIA', neighborhood: '', order_name: path, order_id: path,
      items: [{ id: path, code: '001', sale_price_cents: 100 }], installments: 3, total_sale_price_cents: 100,
      created_at: '2026-12-09T12:00:00Z', export_scope: 'selected' }) as any);
    component.exportClientOrder(); flushMicrotasks(); tick(1000);
    expect(api.request.calls.count()).toBe(2);
    expect(api.request).toHaveBeenCalledWith('POST', '/orders-manual/o1/clients/c1/document', { item_ids: ['i1'] });
    expect(api.request).toHaveBeenCalledWith('POST', '/orders-manual/o2/clients/c1/document', { item_ids: ['i2'] });
    expect(download).toHaveBeenCalledTimes(1); expect(component.exportSelectionCount).toBe(2);
    expect(component.error).toBe('');
  }));
  it('offers Normal and A4 models and enables the model choice only for PDF', async () => {
    component.customer = { id: 'c1' } as ManualRecord; fixture.detectChanges(); await fixture.whenStable();
    const select = fixture.nativeElement.querySelector('select[aria-label="Modelo do PDF"]') as HTMLSelectElement;
    expect(component.exportPdfLayout).toBe('normal'); expect(select.disabled).toBeFalse();
    expect(Array.from(select.options).map(option => option.text)).toEqual(['Normal', 'A4']);
    component.exportFormat = 'csv'; fixture.detectChanges(); await fixture.whenStable(); expect(select.disabled).toBeTrue();
  });
  it('offers Web planilha and renders one replaceable card without download or new windows', async () => {
    component.customer = { id: 'c1' } as ManualRecord; component.clientFilters['order_id'] = 'o1'; component.exportFormat = 'WEB_SPREADSHEET';
    const download = spyOn(HTMLAnchorElement.prototype, 'click'), open = spyOn(window, 'open');
    api.request.and.returnValue(of({ order_name: 'VER5', items: [{ code: '001', cost_price_cents: 2390, value_cents: 2490, sale_price_cents: 3346 }] }));
    component.exportClientOrder(); fixture.detectChanges(); await fixture.whenStable();
    expect(component.webSpreadsheet!.summary.count).toBe(1);
    expect(fixture.nativeElement.querySelectorAll('app-web-spreadsheet').length).toBe(1);
    const select = fixture.nativeElement.querySelector('select[aria-label="Modelo do PDF"]') as HTMLSelectElement;
    expect(select.disabled).toBeTrue(); expect(select.selectedOptions[0].text).toBe('Não aplicável');
    expect(download).not.toHaveBeenCalled(); expect(open).not.toHaveBeenCalled();
    api.request.and.returnValue(of({ order_name: 'OUTRO', items: [{ code: '002', sale_price_cents: 777 }] }));
    component.exportClientOrder(); fixture.detectChanges();
    expect(component.webSpreadsheet!.rows[0][0]).toBe('OUTRO');
    expect(component.webSpreadsheet!.summary.saleCents).toBe(777);
    expect(fixture.nativeElement.querySelectorAll('app-web-spreadsheet').length).toBe(1);
  });
  it('offers Web planilha pagamento and renders the nine payment columns without downloads or duplicated totals', async () => {
    component.customer = { id: 'c1', name: 'MARIA' } as ManualRecord; component.clientFilters['order_id'] = 'o1'; component.exportFormat = 'WEB_SPREADSHEET_PAYMENT';
    const download = spyOn(HTMLAnchorElement.prototype, 'click'), open = spyOn(window, 'open');
    api.request.calls.reset(); api.request.and.returnValue(of({ customer_name: 'MARIA', order_name: 'VER5', installments: 3, total_sale_price_cents: 12000, payment_data_included: true,
      installment_schedule: [{ number: 1, amount_cents: 4000, due_date: '2027-01-10' }, { number: 2, amount_cents: 4000, due_date: '2027-02-10' }, { number: 3, amount_cents: 4000, due_date: '2027-03-10' }],
      items: [{ code: '004703', barcode: '7900461004704', brand_name: 'Marca A', sale_price_cents: 12000, payment_allocation: { base_cents: 4000, extra_cents: 0, extra_start: 0 } }] }));
    component.exportClientOrder(); fixture.detectChanges(); await fixture.whenStable();
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1/clients/c1/document', undefined, { include_payment_data: 'true' });
    const grid = fixture.nativeElement.querySelector('app-web-spreadsheet') as HTMLElement;
    expect(grid.textContent).toContain('Planilha de pagamento do pedido'); expect(grid.textContent).toContain('10/01/2027');
    expect(Array.from(grid.querySelectorAll('.field-names th')).slice(1).map(cell => cell.textContent!.trim())).toEqual(['Cliente', 'N° NF', 'Marca', 'Custo', 'Parcela', 'Data', 'Situacao', 'Conta', 'Valor Real']);
    expect(grid.querySelectorAll('tbody tr').length).toBe(3); expect(grid.querySelectorAll('tbody input').length).toBe(0);
    const rows = Array.from(grid.querySelectorAll('tbody tr')).map(row => Array.from(row.querySelectorAll('td')).map(cell => cell.textContent!.trim()));
    expect(rows.map(row => row[1])).toEqual(['7900461004704', '7900461004704', '7900461004704']);
    expect(rows.map(row => row[4])).toEqual(['1° PARCELA', '2° PARCELA', '3° PARCELA']);
    expect(rows.every(row => /40,00/.test(row[3]) && row[3] === row[8] && row[7] === '')).toBeTrue();
    expect(grid.querySelector('.summary')!.textContent!.match(/120,00/g)!.length).toBe(2);
    const model = fixture.nativeElement.querySelector('select[aria-label="Modelo do PDF"]') as HTMLSelectElement;
    expect(model.disabled).toBeTrue(); expect(model.selectedOptions[0].text).toBe('Não aplicável');
    expect(download).not.toHaveBeenCalled(); expect(open).not.toHaveBeenCalled();
    // The standard Web planilha uses the same single card and its original schema.
    component.exportFormat = 'WEB_SPREADSHEET'; api.request.calls.reset();
    component.exportClientOrder(); fixture.detectChanges();
    expect(fixture.nativeElement.querySelectorAll('app-web-spreadsheet').length).toBe(1);
    expect(grid.textContent).toContain('Planilha de exportação do pedido');
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1/clients/c1/document', undefined, {});
  });
  it('uses the exact hidden selected unit IDs in payment export requests', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportScope = 'selected'; component.exportFormat = 'WEB_SPREADSHEET_PAYMENT';
    component.toggleExportItem({ id: 'i1', order_id: 'o2' } as ManualRecord, true); component.clientItems = [];
    api.request.calls.reset(); api.request.and.returnValue(of({ customer_name: 'MARIA', order_name: 'VER5', installments: 1, payment_data_included: true,
      installment_schedule: [{ number: 1, amount_cents: 100, due_date: '' }], items: [{ code: '001', sale_price_cents: 100, payment_allocation: { base_cents: 100, extra_cents: 0, extra_start: 0 } }] }));
    component.exportClientOrder();
    expect(api.request).toHaveBeenCalledOnceWith('POST', '/orders-manual/o2/clients/c1/document', { item_ids: ['i1'], include_payment_data: true });
    expect(spreadsheetRowCount(component.webSpreadsheet!)).toBe(1); expect(component.exportSelectionCount).toBe(1);
  });
  it('requires authoritative payment metadata and preserves the last successful sheet on errors', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.clientFilters['order_id'] = 'o1'; component.exportFormat = 'WEB_SPREADSHEET';
    api.request.and.returnValue(of({ order_name: 'VER5', items: [{ code: '001', sale_price_cents: 100 }] })); component.exportClientOrder();
    const previous = component.webSpreadsheet;
    component.exportFormat = 'WEB_SPREADSHEET_PAYMENT'; component.exportClientOrder();
    expect(component.webSpreadsheet).toBe(previous); expect(component.error).toContain('pagamento indisponíveis'); expect(component.loading).toBeFalse(); expect(component.exporting).toBeFalse();
  });
  it('replaces a payment sheet with an empty state when a new export has no matching items', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportFormat = 'WEB_SPREADSHEET_PAYMENT'; component.clientFilters['order_id'] = 'o1';
    api.request.and.returnValue(of({ order_name: 'VER5', items: [] })); component.exportClientOrder();
    expect(spreadsheetRowCount(component.webSpreadsheet!)).toBe(0); expect(component.webSpreadsheet!.title).toContain('pagamento'); expect(component.error).toBe('');
  });
  it('uses applied filters across all orders rather than the visible list or unapplied edits', () => {
    component.customer = { id: 'c1' } as ManualRecord;
    component.clientFilters = { code: '001', checked: 'true' }; component.applyClientFilters();
    component.clientFilters['code'] = 'unapplied'; component.clientItems = [];
    component.exportScope = 'filtered'; component.exportFormat = 'WEB_SPREADSHEET';
    api.request.calls.reset(); api.request.and.callFake((_method: string, path: string) => of(path.endsWith('order-options')
      ? { orders: [{ order_id: 'o1' }, { order_id: 'o2' }] }
      : { order_name: path, items: [{ code: '001', sale_price_cents: 100 }] }) as any);
    component.exportClientOrder();
    expect(component.webSpreadsheet!.rows.length).toBe(2);
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1/clients/c1/document', undefined, { code: '001', checked: 'true' });
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o2/clients/c1/document', undefined, { code: '001', checked: 'true' });
  });
  it('exports hidden selected units in Web planilha and preserves the operational selection', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportScope = 'selected'; component.exportFormat = 'WEB_SPREADSHEET';
    component.toggleExportItem({ order_id: 'o1', id: 'i1' } as ManualRecord, true);
    component.toggleExportItem({ order_id: 'o2', id: 'i2' } as ManualRecord, true);
    component.clientItems = []; component.clientFilters['order_id'] = 'other';
    api.request.calls.reset(); api.request.and.returnValue(of({ order_name: 'VER5', items: [{ code: 'selected', sale_price_cents: 123 }] }));
    component.exportClientOrder();
    expect(api.request).toHaveBeenCalledWith('POST', '/orders-manual/o1/clients/c1/document', { item_ids: ['i1'] });
    expect(api.request).toHaveBeenCalledWith('POST', '/orders-manual/o2/clients/c1/document', { item_ids: ['i2'] });
    expect(component.webSpreadsheet!.rows.length).toBe(2); expect(component.exportSelectionCount).toBe(2);
  });
  it('replaces old results with a zero-total empty state and handles a customer without orders', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportFormat = 'WEB_SPREADSHEET'; component.clientFilters['order_id'] = 'o1';
    api.request.and.returnValue(of({ order_name: 'VER5', items: [{ code: 'old', sale_price_cents: 123 }] })); component.exportClientOrder();
    api.request.and.returnValue(of({ order_name: 'VER5', items: [] })); component.exportClientOrder();
    expect(component.webSpreadsheet!.rows).toEqual([]); expect(component.webSpreadsheet!.summary.saleCents).toBe(0);
    component.clientFilters['order_id'] = ''; api.request.and.returnValue(of({ orders: [] })); component.exportClientOrder();
    expect(component.webSpreadsheet!.rows).toEqual([]); expect(component.error).toBe('');
  });
  it('shows loading and ignores export responses after closing or switching the customer', () => {
    const result = new Subject<any>();
    component.customer = { id: 'c1' } as ManualRecord; component.exportFormat = 'WEB_SPREADSHEET'; component.clientFilters['order_id'] = 'o1';
    api.request.and.returnValue(result); component.exportClientOrder();
    expect(component.exporting).toBeTrue(); expect(component.loading).toBeTrue();
    component.closeCustomer(); result.next({ order_name: 'old', items: [{ code: 'old' }] }); result.complete();
    expect(component.webSpreadsheet).toBeUndefined(); expect(component.exporting).toBeFalse(); expect(component.loading).toBeFalse();
  });
  it('handles the server empty-order response without masking other server errors', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportFormat = 'WEB_SPREADSHEET'; component.clientFilters['order_id'] = 'o1';
    api.request.and.returnValue(throwError(() => ({ error: { message: 'pedido sem itens para este cliente' } })));
    component.exportClientOrder(); expect(component.webSpreadsheet!.rows).toEqual([]); expect(component.error).toBe('');
  });
  it('reports export failures and releases loading without discarding the last successful sheet', () => {
    component.customer = { id: 'c1' } as ManualRecord; component.exportFormat = 'WEB_SPREADSHEET'; component.clientFilters['order_id'] = 'o1';
    api.request.and.returnValue(of({ order_name: 'VER5', items: [{ code: 'saved' }] })); component.exportClientOrder();
    const previous = component.webSpreadsheet;
    api.request.and.returnValue(throwError(() => new Error('Falha de rede'))); component.exportClientOrder();
    expect(component.webSpreadsheet).toBe(previous); expect(component.error).toBe('Falha de rede');
    expect(component.exporting).toBeFalse(); expect(component.loading).toBeFalse();
  });
  it('saves the customer date and a boolean fixed-day flag with its revision', () => {
    component.customer = { id:'c1',name:'MARIA',status:'draft',revision:3,installment_start_date:'2026-11-20',fixed_due_day:true } as ManualRecord;
    api.request.calls.reset(); api.request.and.returnValue(of(component.customer)); component.saveCustomer();
    const call = api.request.calls.allArgs().find(args=>args[0]==='PATCH');
    expect((call![2] as any).installment_start_date).toBe('2026-11-20');
    expect((call![2] as any).fixed_due_day).toBeTrue(); expect((call![2] as any).expected_revision).toBe(3);
    expect((call![2] as any).installments).toBeUndefined();
  });
  it('rejects invalid dates and fixed-day settings without a date', () => {
    component.customer = { id:'c1',name:'MARIA',status:'draft',installment_start_date:'2026-02-30' } as ManualRecord;
    api.request.calls.reset(); component.saveCustomer(); expect(api.request).not.toHaveBeenCalled();
    component.customer.installment_start_date='';component.customer.fixed_due_day=true;component.saveCustomer();expect(api.request).not.toHaveBeenCalled();
    expect(component.error).toContain('data');
  });
  it('shows the customer fields and the group date editor with an affected-client count', () => {
    component.openCustomer();fixture.detectChanges();expect(fixture.nativeElement.textContent).toContain('Data início parcelamento');
    expect(fixture.nativeElement.textContent).toContain('Vencimento dia fixo');
    const group = {id:'o1',name:'GRUPO VERÃO',brand:'Marca',revision:7} as ManualRecord;
    api.request.and.returnValue(of({order:group,clients:[{id:'c1',name:'MARIA',revision:0}]}));component.editOrderDates(group);fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('1 cliente(s) neste grupo');
    expect(component.orderDateStart).toBe('');expect(component.orderDateFixed).toBeFalse();
  });
  it('saves a group default then applies versioned batches without changing installment counts', () => {
    const group = {id:'o1',name:'Grupo',revision:7} as ManualRecord;
    component.orderDates=group;component.orderDateStart='2026-11-10';component.orderDateFixed=false;component.orderDateApplyAll=true;
    component.orderDateClients=Array.from({length:91},(_,index)=>({id:`c${index}`,name:'Cliente',revision:index}));
    api.request.calls.reset();api.request.and.callFake((method:string)=>of(method==='PATCH'?{...group,revision:8,schedule_revision:4}:{updated_count:90}) as any);
    component.saveOrderDates(); const calls=api.request.calls.allArgs();
    expect(calls.length).toBe(3);expect(calls[0][0]).toBe('PATCH');
    expect((calls[0][2] as any).expected_revision).toBe(7);expect((calls[1][2] as any).clients.length).toBe(90);
    expect((calls[2][2] as any).clients).toEqual([{id:'c90',expected_revision:90}]);
    expect((calls[1][2] as any).schedule_revision).toBe(4);expect((calls[1][2] as any).installments).toBeUndefined();
    expect(component.message).toContain('91 cliente(s)');expect(component.orderDates).toBeUndefined();
  });
  it('reports a partially applied group without silently repeating previous batches', () => {
    const group={id:'o1',name:'Grupo',revision:0} as ManualRecord;component.orderDates=group;component.orderDateStart='2026-11-10';component.orderDateApplyAll=true;
    component.orderDateClients=Array.from({length:91},(_,index)=>({id:`c${index}`,name:'Cliente',revision:0}));
    let batch=0;api.request.and.callFake((method:string)=>method==='PATCH'?of({...group,schedule_revision:1}) as any:++batch===1?of({updated_count:90}) as any:throwError(()=>({message:'conflito'})));
    component.saveOrderDates();expect(component.message).toContain('90 cliente(s)');expect(component.error).toBe('conflito');
    expect(component.orderDates).toBeUndefined();
  });
});
