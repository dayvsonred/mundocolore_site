import { ManualOrderDocument, ManualRecord } from '../../../core/services/manual-orders.service';
import { combineManualOrders, createManualOrderPdf, csvContent, exportManualOrder, exportRows, installmentValues } from './manual-order-export';

const doc = (): ManualOrderDocument => ({
  customer_name: 'MARIA DA CONCEIÇÃO', neighborhood: 'CENTRO', order_name: 'VERÃO 2026', order_id: 'o1',
  created_at: '2026-12-09T12:00:00Z', total_sale_price_cents: 10401, installments: 3,
  items: [
    { id: 'i1', code: '001', color: '000106', size: 'P', description: 'Descrição; "com aspas"', barcode: '7900333550780', cost_price_cents: 10000, value_cents: 8000, use_csv_price: true, spread_percent: 30, sale_price_cents: 10400 },
    { id: 'i2', code: '002', color: '0', size: 'U', sale_price_cents: 1 }
  ] as unknown as ManualRecord[]
});

describe('Manual order export', () => {
  it('keeps the receipt data, repeated units and installment cents in the CSV', () => {
    const data = doc(), rows = exportRows(data), csv = csvContent(rows);
    expect(csv.startsWith('\ufeff')).toBeTrue(); expect(csv).toContain('MARIA DA CONCEIÇÃO');
    expect(csv).toContain('"Descrição; ""com aspas"""'); expect(csv).toContain('"104,01"');
    for (const label of ['Custo (R$)', 'Valor CSV', 'Valor planilha', 'Spread']) expect(csv).not.toContain(label);
    expect(rows[6]).toEqual(['Item', 'Descrição', 'Roupa', 'Cor', 'Tamanho', 'Código de barras', 'Quantidade', 'Conferência', 'Venda (R$)']);
    expect(installmentValues(10401, 3)).toEqual([3467, 3467, 3467]);
    expect(installmentValues(100, 3)).toEqual([34, 33, 33]);
    expect(csvContent([['=SUM(A1)', '  +123', '@text', '001'], [0, 1.25]])).toContain("'  +123");
  });
  it('creates an actual BIFF8 XLS with numbers and leading-zero text preserved', async () => {
    let blob: Blob | undefined;
    spyOn(URL, 'createObjectURL').and.callFake(value => { blob = value as Blob; return 'blob:test'; });
    spyOn(URL, 'revokeObjectURL'); spyOn(HTMLAnchorElement.prototype, 'click');
    await exportManualOrder(doc(), 'xls');
    const XLSX = await import('xlsx');
    const bytes = new Uint8Array(await blob!.arrayBuffer());
    expect(Array.from(bytes.slice(0, 8))).toEqual([208, 207, 17, 224, 161, 177, 26, 225]);
    const book = XLSX.read(bytes, { type: 'array' }), sheet = book.Sheets[book.SheetNames[0]];
    expect(sheet['C8'].v).toBe('001'); expect(sheet['F8'].v).toBe('7900333550780');
    expect(sheet['I8'].v).toBe(104); expect(sheet['I8'].t).toBe('n');
    expect(sheet['J8']).toBeUndefined();
  });
  it('combines every order in one file while preserving each order and its installments', () => {
    const first = doc(), second = { ...doc(), order_id: 'o2', order_name: 'INVERNO', installments: 2 };
    const combined = combineManualOrders([first, second]);
    expect(combined.items.length).toBe(4); expect(combined.total_sale_price_cents).toBe(20802);
    const csv = csvContent(exportRows(combined));
    expect(csv).toContain('INVERNO'); expect(csv).toContain('VERÃO');
    expect(csv).toContain('"52,01"'); expect(csv).toContain('"208,02"');
    expect(() => combineManualOrders([])).toThrowError('Nenhum item encontrado para exportar.');
  });
  it('creates a PDF and paginates a long receipt without dropping the total', async () => {
    const data = doc();
    data.items = Array.from({ length: 80 }, () => data.items[0]);
    data.total_sale_price_cents = 80 * 10400;
    const blob = await createManualOrderPdf(data), text = await blob.text();
    expect(blob.type).toBe('application/pdf'); expect(text.startsWith('%PDF')).toBeTrue();
    expect((text.match(/\/Type \/Page\b/g) || []).length).toBeGreaterThan(1);
  });
  it('labels selected units without restoring omitted items or internal price columns', () => {
    const data = { ...doc(), export_scope: 'selected' as const, items: [doc().items[0]], total_sale_price_cents: 10400 };
    const csv = csvContent(exportRows(data));
    expect(csv).toContain('Itens selecionados do pedido'); expect(csv).not.toContain('Pedido completo');
    expect(csv).not.toContain('"002"'); expect(csv).toContain('"104"');
    for (const label of ['Custo (R$)', 'Valor CSV', 'Valor planilha', 'Spread']) expect(csv).not.toContain(label);
  });
  it('keeps the existing Normal width and offers a separate wider A4 layout', async () => {
    const data = doc(), normal = await createManualOrderPdf(data), explicit = await createManualOrderPdf(data, 'normal');
    const a4 = await createManualOrderPdf(data, 'a4');
    const size = async (blob: Blob) => (await blob.text()).match(/\/MediaBox \[0 0 ([\d.]+) ([\d.]+)\]/)!.slice(1).map(Number);
    const normalSize = await size(normal), a4Size = await size(a4);
    expect(await size(explicit)).toEqual(normalSize);
    expect(normalSize[0]).toBeCloseTo(80 * 72 / 25.4, 1);
    expect(a4Size[0]).toBeCloseTo(210 * 72 / 25.4, 1); expect(a4Size[1]).toBeCloseTo(297 * 72 / 25.4, 1);
  });
  it('paginates spaced A4 rows and multiple selected orders', async () => {
    const first = { ...doc(), export_scope: 'selected' as const };
    first.items = Array.from({ length: 45 }, (_, index) => ({ ...first.items[0], id: String(index) }));
    first.total_sale_price_cents = 45 * 10400;
    const second = { ...doc(), order_name: 'INVERNO', order_id: 'o2', export_scope: 'selected' as const };
    const blob = await createManualOrderPdf(combineManualOrders([first, second]), 'a4');
    const text = await blob.text();
    expect(blob.type).toBe('application/pdf'); expect((text.match(/\/Type \/Page\b/g) || []).length).toBeGreaterThan(2);
  });
  it('exports installment due dates while preserving numeric values and the product columns', () => {
    const data = doc(); data.installment_schedule = [
      {number:1,amount_cents:3467,due_date:'2026-11-10'},
      {number:2,amount_cents:3467,due_date:'2026-12-10'},
      {number:3,amount_cents:3467,due_date:'2027-01-09'}
    ];
    const rows = exportRows(data), csv = csvContent(rows);
    expect(csv).toContain('Vencimento'); expect(csv).toContain('"09/01/2027"');
    expect(rows[rows.length-1]).toEqual(['3ª',34.67,'09/01/2027']);
    expect(rows[6].length).toBe(9); expect(csv).not.toContain('Spread');
  });
});
