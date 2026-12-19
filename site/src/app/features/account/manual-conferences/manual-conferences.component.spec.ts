import { CommonModule } from '@angular/common';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { FormsModule } from '@angular/forms';
import { MatDialog } from '@angular/material/dialog';
import { Subject, of, throwError } from 'rxjs';
import { ManualConferencesService } from '../../../core/services/manual-conferences.service';
import { ManualOrdersService, ManualRecord } from '../../../core/services/manual-orders.service';
import { ConferenceRow, ConferenceSaveRequest, ConferenceSaveResult, automaticConferenceSale, conferenceExportRows, conferenceMoney, conferenceMoneyText, conferenceTotals, emptyConferenceFilters, filterConferenceRows } from './manual-conference.model';
import { ManualConferencesComponent } from './manual-conferences.component';
import { conferenceWorkbook } from './manual-conference-export';

function row(index = 0, extra: Partial<ConferenceRow> = {}): ConferenceRow {
  return { id: `unit-${String(index).padStart(4, '0')}`, order_id: 'order-1', order_name: 'Verão 2026', client_id: 'client-1', client_name: 'Maria',
    code: '00123', color: 'Azul', size: 'P', bipado: true, revision: 2, cost_price_cents: 1000, sale_price_cents: 1300, system_cost_price_cents: 1000,
    system_sale_price_cents: 1300, value_cents: 2000, use_csv_price: false, spread_percent: 30, manual_cost: false, manual_sale: false,
    snapshot_saved: true, costText: '10,00', saleText: '13,00', note: '', ...extra };
}

describe('Conference money and exports', () => {
  it('writes a real Excel workbook with numeric money, formulas, text codes and matching summary totals', async () => {
    const XLSX = await import('xlsx'), rows = [row(), row(1, { code: '=2+2', sale_price_cents: 500 })];
    const book = conferenceWorkbook(XLSX, rows, 'filtered', true, emptyConferenceFilters(), new Date('2026-12-12T15:00:00Z'));
    const restored = XLSX.read(XLSX.write(book, { type: 'array', bookType: 'xlsx' }), { type: 'array', cellNF: true });
    const sheet = restored.Sheets['Conferência'];
    expect(sheet['D2'].t).toBe('s'); expect(sheet['D2'].v).toBe('00123'); expect(sheet['D3'].v).toBe('=2+2'); expect(sheet['D3'].f).toBeUndefined();
    expect(sheet['H2'].t).toBe('n'); expect(sheet['H2'].v).toBe(10); expect(sheet['J3'].f).toBe('I3-H3'); expect(sheet['J3'].v).toBe(-5);
    expect(sheet['H4'].f).toBe('SUM(H2:H3)'); expect(sheet['I4'].v).toBe(18); expect(sheet['J4'].v).toBe(-2);
    expect(sheet['!autofilter']?.ref).toBe('A1:N3'); expect(restored.Sheets['Resumo']['B4'].v).toContain('não salvas');
  });
  it('preserves cents for Brazilian, decimal-dot, grouped and zero values', () => {
    expect(['0', '0,00', '0.01', '10,01', '1.234,56', 'R$ 1.234,56', '100000000000,00'].map(value => conferenceMoney(value)))
      .toEqual([0, 0, 1, 1001, 123456, 123456, 10000000000000]);
    ['', '-1', '1,001', 'NaN', '1e3', '1.23.45', '1,234.56'].forEach(value => expect(conferenceMoney(value)).toBeUndefined());
    expect(conferenceMoneyText(1)).toBe('0,01');
    const large = row(0, { cost_price_cents: 99999999999, spread_percent: 9999.99 });
    const expected = Number((BigInt(99999999999) * BigInt(1009999) + BigInt(5000)) / BigInt(10000));
    expect(automaticConferenceSale(large)).toBe(expected);
  });
  it('keeps CSV as the sale base even with a zero adjusted cost', () => {
    const item = row(0, { use_csv_price: true, cost_price_cents: 0 });
    expect(automaticConferenceSale(item)).toBe(2600);
    item.value_cents = 0; expect(automaticConferenceSale(item)).toBe(0);
  });
  it('exports each repeated unit, exact totals, negative profit and text codes', () => {
    const rows = [row(), row(1, { sale_price_cents: 500 })], data = conferenceExportRows(rows);
    expect(data.length).toBe(4); expect(data[1][3]).toBe('00123');
    expect(data[2][9]).toBe(-5); expect(data[3].slice(7)).toEqual([20, 18, -2]);
    expect(conferenceTotals(rows)).toEqual({ cost: 2000, sale: 1800, profit: -200, valid: true });
  });
  it('combines accent-insensitive filters with prices, checked and CSV flags', () => {
    const rows = [row(), row(1, { client_name: 'João', use_csv_price: true, bipado: false, manual_sale: true })];
    const filters = { ...emptyConferenceFilters(), checked: '', client: 'JOAO', csv: 'true', adjusted: 'true', saleMin: '13,00', saleMax: '13,00' };
    expect(filterConferenceRows(rows, filters).map(item => item.id)).toEqual(['unit-0001']);
    filters.checked = 'true'; expect(filterConferenceRows(rows, filters)).toEqual([]);
  });
});

describe('Manual conference page', () => {
  let fixture: ComponentFixture<ManualConferencesComponent>, component: ManualConferencesComponent;
  let api: jasmine.SpyObj<ManualConferencesService>, manual: jasmine.SpyObj<ManualOrdersService>, dialog: jasmine.SpyObj<MatDialog>;
  beforeEach(async () => {
    api = jasmine.createSpyObj('conference', ['orders', 'conference', 'save']);
    manual = jasmine.createSpyObj('manual', ['request']); dialog = jasmine.createSpyObj('dialog', ['open']);
    api.orders.and.returnValue(of([{ id: 'order-1', name: 'Verão 2026' }, { id: 'order-2', name: 'Inverno 2026' }] as ManualRecord[]));
    api.conference.and.callFake(id => of({ revision: id === 'order-1' ? 4 : 0,
      rows: id === 'order-1' ? Array.from({ length: 201 }, (_, index) => row(index)) : [row(202, { order_id: id, order_name: 'Inverno 2026', bipado: false })] }));
    await TestBed.configureTestingModule({ imports: [CommonModule, FormsModule], declarations: [ManualConferencesComponent], providers: [
      { provide: ManualConferencesService, useValue: api }, { provide: ManualOrdersService, useValue: manual }, { provide: MatDialog, useValue: dialog }
    ] }).compileComponents();
    fixture = TestBed.createComponent(ManualConferencesComponent); component = fixture.componentInstance; fixture.detectChanges(); await fixture.whenStable(); fixture.detectChanges();
  });
  afterEach(() => fixture.destroy());

  it('starts on checked units, totals all pages and selects beyond the displayed page', () => {
    expect(component.rows.length).toBe(202); expect(component.filteredRows.length).toBe(201); expect(component.pageRows.length).toBe(100);
    expect(component.totals).toEqual({ cost: 201000, sale: 261300, profit: 60300, valid: true });
    expect(fixture.nativeElement.querySelectorAll('tbody tr').length).toBe(100);
    component.selectAll(true); component.exportScope = 'selected'; expect(component.exportRows.length).toBe(201);
    component.page = 2; fixture.detectChanges(); expect(fixture.nativeElement.querySelector('tbody .row-number').textContent.trim()).toBe('201');
    component.filters.checked = ''; component.applyFilters(); expect(component.filteredRows.length).toBe(202);
  });
  it('recalculates automatic sale from adjusted cost and preserves an explicit sale', () => {
    const item = component.rows[0];
    component.editMoney(item, 'cost', '20,00'); expect(item.sale_price_cents).toBe(2600); expect(item.manual_cost).toBeTrue();
    component.editMoney(item, 'sale', '0,00'); component.editMoney(item, 'cost', '30,00');
    expect(item.sale_price_cents).toBe(0); expect(component.totals.profit).toBe(60300 - 300 - 3000);
    component.restoreAutomatic(item); expect(item.cost_price_cents).toBe(1000); expect(item.sale_price_cents).toBe(1300); expect(item.manual_sale).toBeFalse(); expect(component.changed.size).toBe(0);
  });
  it('binds editing in the rendered spreadsheet to the draft and automatic sale', async () => {
    component.sheetMode = true; fixture.detectChanges();
    const input = fixture.nativeElement.querySelector('.money-cell input') as HTMLInputElement;
    input.value = '20,00'; input.dispatchEvent(new Event('input', { bubbles: true }));
    await fixture.whenStable(); fixture.detectChanges();
    expect(component.pageRows[0].cost_price_cents).toBe(2000); expect(component.pageRows[0].sale_price_cents).toBe(2600);
    expect(component.changed.size).toBe(1); expect(fixture.nativeElement.querySelector('tbody tr').classList.contains('changed')).toBeTrue();
  });
  it('registers only unsaved filtered units while retaining edits hidden by later filters', () => {
    component.rows.forEach(item => item.snapshot_saved = false);
    expect(component.pendingRows.length).toBe(201);
    const hidden = component.rows.find(item => !item.bipado)!;
    component.editMoney(hidden, 'sale', '15,00'); expect(component.pendingRows.length).toBe(202);
    component.filters.client = 'Outro nome'; component.applyFilters();
    expect(component.pendingRows).toEqual([hidden]);
  });
  it('disables save/export for invalid amounts and cancel restores the baseline', () => {
    component.reason = 'Ajuste de custo'; const item = component.rows[0];
    component.editMoney(item, 'cost', ''); expect(component.invalid.size).toBe(1); expect(component.canExport).toBeFalse(); expect(component.canSave).toBeFalse();
    component.cancel(); expect(component.invalid.size).toBe(0); expect(component.rows[0].costText).toBe('10,00'); expect(component.changed.size).toBe(0);
  });
  it('persists order price choices with both revisions, and updates the saved baseline', () => {
    const result = new Subject<ConferenceSaveResult>(); api.save.and.returnValue(result);
    component.reason = 'Correção do pedido'; component.editMoney(component.rows[0], 'sale', '25,00'); component.save(); component.save();
    expect(api.save.calls.count()).toBe(1);
    const [id, body] = api.save.calls.mostRecent().args;
    expect(id).toBe('order-1'); expect(body.expected_revision).toBe(4); expect(body.reason).toBe('Correção do pedido');
    expect(body.rows).toEqual([jasmine.objectContaining({ id: component.rows[0].id, sale_price_cents: 2500, expected_item_revision: 2, manual_sale: true })]);
    expect(component.saving).toBeTrue();
    result.next({ revision: 5, saved_at: '2026-12-12T15:00:00Z', saved_count: 1, item_revisions: { [component.rows[0].id]: 3 } }); result.complete();
    expect(component.saving).toBeFalse(); expect(component.changed.size).toBe(0); expect(component.rows[0].revision).toBe(3); expect(component.revisions['order-1']).toBe(5);
    expect(component.message).toContain('pedidos manuais');
    component.cancel(); expect(component.rows[0].sale_price_cents).toBe(2500);
  });
  it('keeps unsaved drafts and reports completed batches after a later conflict', () => {
    component.rows.slice(0, 81).forEach(item => component.editMoney(item, 'sale', '25,00')); component.reason = 'Revisão de venda';
    let calls = 0;
    api.save.and.callFake((_id, body: ConferenceSaveRequest) => {
      calls++;
      if (calls === 2) return throwError(() => ({ status: 409, error: { message: 'Item alterado' } }));
      return of({ revision: 5, saved_at: '', saved_count: body.rows.length, item_revisions: Object.fromEntries(body.rows.map(item => [item.id, 3])) });
    });
    component.save();
    expect(api.save.calls.count()).toBe(2); expect(component.changed.size).toBe(41); expect(component.stale).toBeTrue(); expect(component.error).toContain('40 peça(s) já foram salvas');
    expect(api.save.calls.argsFor(1)[1].expected_revision).toBe(5);
    component.cancel(); expect(component.rows[0].sale_price_cents).toBe(2500); expect(component.rows[80].sale_price_cents).toBe(1300);
  });
  it('pastes two monetary columns across pages and rejects an invalid range without partial edits', () => {
    const paste = (text: string) => { const data = new DataTransfer(); data.setData('text/plain', text); return new ClipboardEvent('paste', { clipboardData: data, cancelable: true }); };
    component.pasteMoney(paste('20,00\t25,00\r\n30,00\t35,00\r\n40,00\t45,00\r\n'), 99, 'cost');
    expect(component.filteredRows[99].sale_price_cents).toBe(2500); expect(component.filteredRows[101].cost_price_cents).toBe(4000); expect(component.changed.size).toBe(3);
    component.pasteMoney(paste('12,00\t13,00\ninválido\t1,00'), 10, 'cost');
    expect(component.filteredRows[10].cost_price_cents).toBe(1000); expect(component.changed.size).toBe(3); expect(component.error).toContain('não foi aplicada');
  });
  it('uses the same editable cells in spreadsheet mode and never exposes a partial total after a failed load', () => {
    component.sheetMode = true; fixture.detectChanges(); expect(fixture.nativeElement.querySelectorAll('.column-letters th').length).toBe(14);
    expect(fixture.nativeElement.querySelector('.money-cell input').disabled).toBeFalse();
    api.conference.and.callFake(id => id === 'order-1' ? of({ rows: [row()], revision: 4 }) : throwError(() => ({ error: { message: 'Falha no segundo pedido' } })));
    component.load(); fixture.detectChanges(); expect(component.ready).toBeFalse(); expect(fixture.nativeElement.querySelector('.total-cards')).toBeNull(); expect(component.error).toBe('Falha no segundo pedido');
  });
  it('blocks adjusting a reserved unit and opens the existing real-order item flow', () => {
    const reserved = component.rows[0]; reserved.reservation_id = 'print-pending'; component.editMoney(reserved, 'sale', '20,00'); expect(component.changed.size).toBe(0);
    dialog.open.and.returnValue({ afterClosed: () => of(undefined) } as any);
    component.openAdd(); component.customerId = 'client-1'; component.addOrderId = 'order-1'; component.addItem();
    expect(dialog.open).toHaveBeenCalledWith(jasmine.any(Function), jasmine.objectContaining({ data: jasmine.objectContaining({ orderId: 'order-1', client: jasmine.objectContaining({ id: 'client-1' }) }) }));
  });
});
