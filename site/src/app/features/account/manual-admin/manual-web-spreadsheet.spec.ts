import { ManualOrderDocument, ManualRecord } from '../../../core/services/manual-orders.service';
import { spreadsheetClipboard } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';
import { manualWebSpreadsheet } from './manual-web-spreadsheet';

describe('Manual web spreadsheet data and clipboard', () => {
  const doc = (items: Partial<ManualRecord>[], name = 'VER5'): ManualOrderDocument => ({
    customer_name: 'MARIA', neighborhood: '', order_id: name, order_name: name, created_at: '',
    installments: 3, total_sale_price_cents: 999999, items: items as ManualRecord[]
  });
  it('maps the ten columns in order and sums the saved prices without applying another spread', () => {
    const source = doc([{ code: '004703', color: '00101', size: '4', bipado: true, use_csv_price: true,
      cost_price_cents: 2390, value_cents: 2500, spread_percent: 40, sale_price_cents: 3333 }]);
    const before = JSON.stringify(source), data = manualWebSpreadsheet([source], 'selected');
    expect(data.rows).toEqual([['VER5', '004703', '00101', '4', 'Bipado', 2390, 2500, 'Sim', 40, 3333]]);
    expect(data.summary).toEqual({ count: 1, costCents: 2390, csvCents: 2500, saleCents: 3333, scope: 'Apenas itens selecionados' });
    expect(JSON.stringify(source)).toBe(before);
  });
  it('keeps documents, repeated units and empty cells in server order', () => {
    const data = manualWebSpreadsheet([doc([{ code: '002' }, { code: '002' }], 'B'), doc([{ code: '001' }], 'A')], 'all');
    expect(data.rows.map(row => [row[0], row[1]])).toEqual([['B', '002'], ['B', '002'], ['A', '001']]);
    expect(data.rows[0].slice(2, 4)).toEqual(['', '']);
    expect(data.summary.count).toBe(3);
    expect(data.rows[0][7]).toBe('Não');
  });
  it('handles empty documents and combined documents without duplicating their flattened items', () => {
    const empty = manualWebSpreadsheet([], 'filtered');
    expect(empty.rows).toEqual([]); expect(empty.summary.costCents).toBe(0);
    const parent = { ...doc([{ code: 'duplicate' }]), orders: [doc([{ code: 'real' }])] };
    expect(manualWebSpreadsheet([parent], 'all').rows.map(row => row[1])).toEqual(['real']);
  });
  it('produces rectangular TSV with Brazilian numeric currencies and no operational controls', () => {
    const data = manualWebSpreadsheet([doc([{ code: '001', color: '', size: 'P', sale_price_cents: 123456, spread_percent: 30 }])], 'all');
    const copied = spreadsheetClipboard(data, { top: 0, bottom: 0, left: 0, right: 9 }, true);
    const rows = copied.tsv.split('\n');
    expect(rows.length).toBe(2); expect(rows.every(row => row.split('\t').length === 10)).toBeTrue();
    expect(rows[1]).toBe('VER5\t001\t\tP\tNão bipado\t0,00\t0,00\tNão\t30%\t1234,56');
    expect(copied.tsv).not.toContain('R$'); expect(copied.tsv).not.toContain('<');
    expect(copied.html).toContain('x:num="1234.56"'); expect(copied.html).toContain("mso-number-format:'\\@'");
    expect(copied.html).toContain('sdnum="1033;0;@"');
    expect(copied.html).toContain('>001</td>');
  });
  it('copies a single cell or partial rectangle with only the matching optional headers', () => {
    const data = manualWebSpreadsheet([doc([{ code: '001', color: '' }, { code: '002', color: '012' }])], 'all');
    expect(spreadsheetClipboard(data, { top: 0, bottom: 0, left: 1, right: 1 }, false).tsv).toBe('001');
    expect(spreadsheetClipboard(data, { top: 0, bottom: 1, left: 1, right: 2 }, true).tsv).toBe('Roupa\tCor\n001\t\n002\t012');
  });
  it('neutralizes formula-like text and embedded TSV delimiters and escapes auxiliary HTML', () => {
    const data = manualWebSpreadsheet([doc([{ code: ' =HYPERLINK("bad")', color: 'a\tb\nc', size: '<img src=x>' }], '@SUM(1)')], 'all');
    const copied = spreadsheetClipboard(data, { top: 0, bottom: 0, left: 0, right: 3 }, false);
    expect(copied.tsv).toBe("'@SUM(1)\t' =HYPERLINK(\"bad\")\ta b c\t<img src=x>");
    expect(copied.html).not.toContain('<img'); expect(copied.html).toContain('&lt;img');
  });
  it('keeps legitimate negative numeric values numeric', () => {
    const data = manualWebSpreadsheet([doc([{ sale_price_cents: -100 }])], 'all');
    expect(spreadsheetClipboard(data, { top: 0, bottom: 0, left: 9, right: 9 }, false).tsv).toBe('-1,00');
  });
});
