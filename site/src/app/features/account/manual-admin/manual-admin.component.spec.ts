import { ComponentFixture, TestBed } from '@angular/core/testing';
import { FormsModule } from '@angular/forms';
import { CommonModule } from '@angular/common';
import { ActivatedRoute } from '@angular/router';
import { of, throwError } from 'rxjs';
import { ManualAdminComponent } from './manual-admin.component';
import { ManualOrdersService, ManualRecord } from '../../../core/services/manual-orders.service';
import { ProductService } from '../../../core/services/product.service';

describe('ManualAdminComponent', () => {
  let component: ManualAdminComponent;
  let fixture: ComponentFixture<ManualAdminComponent>;
  let api: jasmine.SpyObj<ManualOrdersService>;
  beforeEach(async () => {
    api = jasmine.createSpyObj<ManualOrdersService>('ManualOrdersService', ['request']);
    api.request.and.returnValue(of({ items: [], next_cursor: '' }));
    await TestBed.configureTestingModule({
      declarations: [ManualAdminComponent], imports: [CommonModule, FormsModule],
      providers: [
        { provide: ManualOrdersService, useValue: api },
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
  it('requires explicit selection of existing customers and rejects CSV errors', () => {
    component.preview = { already_imported: false,
      preview: { total_rows: 2, rows: [], clients: ['MARIA'], errors: [], repeated_rows: 1 },
      client_candidates: { MARIA: [{ id: 'c1', name: 'MARIA' } as ManualRecord] } };
    expect(component.ready).toBeFalse(); component.resolutions['MARIA'] = 'c1';
    expect(component.ready).toBeTrue(); component.preview.preview!.errors.push('Valor ausente');
    expect(component.ready).toBeFalse();
  });
  it('saves a customer through the manual endpoint without checkout data', () => {
    component.customer = { id: 'c1', name: 'MARIA', phone: '31999999999', neighborhood: 'CENTRO', status: 'draft' } as ManualRecord;
    api.request.and.returnValue(of(component.customer)); component.saveCustomer();
    const call = api.request.calls.allArgs().find(args => args[0] === 'PATCH');
    expect(call?.[1]).toBe('/customers-manual/c1');
    expect((call?.[2] as Record<string, string>)['neighborhood']).toBe('CENTRO');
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
    expect(text).toContain('DANFE-XML'); expect(text).not.toContain('999.00');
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
});
