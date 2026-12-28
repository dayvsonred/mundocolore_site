import { completeOrderFixture } from '../../../../testing/manual-complete-order.fixture';
import { spreadsheetRow, spreadsheetRowCount, WebSpreadsheetData } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';
import { completeOrderCsv, completeOrderSheet, completeOrderWorkbook, exportCompleteOrder } from './manual-complete-order-export';

describe('Whole order files', () => {
  it('exports the eight normal columns, including both customers, actual costs and DANFE links', () => {
    const data = completeOrderSheet(completeOrderFixture(), 'normal');
    expect(data.columns.map(column => column.label)).toEqual(['Cliente', 'Roupa', 'Cor', 'Tamanho', 'Conferência', 'Preço de custo', 'Valor de venda', 'DANFE']);
    expect(data.rows.length).toBe(2); expect(data.rows[0].slice(0, 7)).toEqual(['MARIA', '001', 'AZUL', 'P', 'Bipado', 9000, 12001]);
    expect(data.rows[1][7]).toBe('Pendente de vínculo');
    const csv = completeOrderCsv(data); expect(csv.startsWith('\ufeff')).toBeTrue(); expect(csv).toContain('"90,00"'); expect(csv).toContain('"120,01"'); expect(csv).toContain('ANA');
  });
  it('exports all payment rows with different customer schedules and reconciles the cent remainder', () => {
    const data = completeOrderSheet(completeOrderFixture(), 'payment');
    expect(spreadsheetRowCount(data)).toBe(5);
    expect(spreadsheetRow(data, 0)[8]).toBe(4001); expect(spreadsheetRow(data, 4)[8]).toBe(3700);
    const csv = completeOrderCsv(data); expect(csv.split('\r\n').length).toBe(6); expect(csv).toContain('19/01/2027'); expect(csv).toContain('"40,01"');
  });
  it('round-trips the downloaded XLS with header AutoFilter, numeric currency, dates and zero-prefixed text', async () => {
    const XLSX = await import('xlsx'), order = completeOrderFixture(); let blob: Blob | undefined;
    spyOn(URL, 'createObjectURL').and.callFake(value => { blob = value as Blob; return 'blob:test'; });
    spyOn(URL, 'revokeObjectURL'); spyOn(HTMLAnchorElement.prototype, 'click');
    await exportCompleteOrder(order, 'payment', 'xls');
    const xml = await blob!.text(); expect(xml).toContain('<AutoFilter');
    const book = XLSX.read(xml.replace(/^\ufeff/, ''), { type: 'string', cellNF: true }), sheet = book.Sheets[book.SheetNames[0]];
    expect(sheet['!autofilter']?.ref).toBe('A1:I6'); expect(sheet['B2'].v).toBe('0123456789012'); expect(sheet['B2'].t).toBe('s');
    expect(sheet['D2'].v).toBe(40.01); expect(sheet['D2'].t).toBe('n'); expect(sheet['F2'].z).toBe('dd/mm/yyyy');
    const normal = XLSX.read(XLSX.write(completeOrderWorkbook(XLSX, completeOrderSheet(order, 'normal')), { bookType: 'xlml', type: 'string' }), { type: 'string' });
    expect(normal.Sheets['Pedido']['!autofilter']?.ref).toBe('A1:H3');
  });
  it('splits sheets at the XLS row limit with repeated headers and filters and retains the last row', async () => {
    const XLSX = await import('xlsx');
    const data: WebSpreadsheetData = { columns: [{ label: 'Cliente', kind: 'text', width: 140 }], rows: [],
      summary: { count: 65536, costCents: 0, csvCents: 0, saleCents: 0, scope: 'all' }, rowSource: { length: 65536, rowAt: index => [`Cliente ${index}`] } };
    const book = completeOrderWorkbook(XLSX, data);
    expect(book.SheetNames.length).toBe(2); expect(book.Sheets['Pedido']['!autofilter']?.ref).toBe('A1:A65536');
    expect(book.Sheets['Pedido 2']['A2'].v).toBe('Cliente 65535'); expect(book.Sheets['Pedido 2']['!autofilter']?.ref).toBe('A1:A2');
  });
  it('protects CSV text from formulas and preserves escaped separators and quotes', () => {
    const order = completeOrderFixture(); order.items[0].client_name = '=SUM(A1)'; order.items[1].color = 'AZUL; "CLARO"';
    const csv = completeOrderCsv(completeOrderSheet(order, 'normal'));
    expect(csv).toContain("'=SUM(A1)"); expect(csv).toContain('AZUL; ""CLARO""');
  });
  it('does not download a cancelled export', async () => {
    const download = spyOn(URL, 'createObjectURL');
    await exportCompleteOrder(completeOrderFixture(), 'normal', 'csv', () => false); expect(download).not.toHaveBeenCalled();
  });
});
