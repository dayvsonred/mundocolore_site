import { ManualOrderDocument } from '../../../core/services/manual-orders.service';
import { spreadsheetClipboard, spreadsheetDateSerial, spreadsheetRow, spreadsheetRowCount } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';
import { manualPaymentWebSpreadsheet } from './manual-payment-web-spreadsheet';

function paymentDocument(price = 12000, installments = 3): ManualOrderDocument {
  return {
    customer_name: 'MARIA', neighborhood: '', order_id: 'o1', order_name: 'VER5', installments,
    created_at: '', total_sale_price_cents: price, payment_data_included: true,
    items: [{ id: 'i1', code: '004703', brand_name: 'Marca A', sale_price_cents: price,
      payment_allocation: { base_cents: Math.floor(price / installments), extra_cents: price % installments, extra_start: 0 } } as any],
    installment_schedule: Array.from({ length: installments }, (_, index) => ({ number: index + 1,
      amount_cents: Math.floor(price / installments) + (index < price % installments ? 1 : 0), due_date: index < 3 ? ['2027-01-10', '2027-02-10', '2027-03-10'][index] : '' }))
  };
}
describe('Payment web spreadsheet', () => {
  it('maps exactly the nine requested columns with one row per product and installment', () => {
    const doc = paymentDocument(), before = JSON.stringify(doc), data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(data.columns.map(column => column.label)).toEqual(['Cliente', 'N° NF', 'Marca', 'Custo', 'Parcela', 'Data', 'Situacao', 'Conta', 'Valor Real']);
    expect(spreadsheetRowCount(data)).toBe(3);
    expect(spreadsheetRow(data, 0)).toEqual(['MARIA', '004703', 'Marca A', 4000, '1° PARCELA', '2027-01-10', 'ABERTO', '', 4000]);
    expect(spreadsheetRow(data, 2)[5]).toBe('2027-03-10'); expect(JSON.stringify(doc)).toBe(before);
    expect(data.title).toBe('Planilha de pagamento do pedido');
  });
  it('counts the sale once and totals installment amounts without adding Custo and Valor Real together', () => {
    const data = manualPaymentWebSpreadsheet([paymentDocument()], 'selected');
    expect(data.summary.count).toBe(1); expect(data.summary.saleCents).toBe(12000);
    expect(data.summaryItems!.map(metric => metric.value)).toEqual([1, 3, 12000, 12000, 'Apenas itens selecionados']);
  });
  it('uses the server allocation to reconcile cent differences across both items and due dates', () => {
    const doc = paymentDocument(1), second = { ...doc.items[0], id: 'i2', payment_allocation: { base_cents: 0, extra_cents: 1, extra_start: 1 } };
    doc.items.push(second); doc.total_sale_price_cents = 2; doc.installment_schedule![1].amount_cents = 1;
    const data = manualPaymentWebSpreadsheet([doc], 'all');
    const rows = Array.from({ length: 6 }, (_, index) => spreadsheetRow(data, index));
    expect(rows.map(row => row[3])).toEqual([1, 0, 0, 0, 1, 0]);
    expect(rows.map(row => row[8])).toEqual(rows.map(row => row[3]));
    expect(rows.map(row => row[4])).toEqual(['1° PARCELA', '2° PARCELA', '3° PARCELA', '1° PARCELA', '2° PARCELA', '3° PARCELA']);
    expect(data.summaryItems![3].value).toBe(2);
  });
  it('preserves document order and different installment counts without merging repeated units', () => {
    const first = paymentDocument(1000, 2), second = paymentDocument(3000, 3);
    second.customer_name = 'ANA'; second.items[0].brand_name = 'Marca B';
    const data = manualPaymentWebSpreadsheet([first, second], 'filtered');
    expect(spreadsheetRowCount(data)).toBe(5); expect(spreadsheetRow(data, 1).slice(3, 5)).toEqual([500, '2° PARCELA']);
    expect(spreadsheetRow(data, 2).slice(0, 5)).toEqual(['ANA', '004703', 'Marca B', 1000, '1° PARCELA']);
    expect(data.summary.saleCents).toBe(4000); expect(data.summary.count).toBe(2);
  });
  it('supports combined documents without counting flattened parent items twice', () => {
    const parent = { ...paymentDocument(), orders: [paymentDocument(2000, 2), paymentDocument(3000, 3)] };
    const data = manualPaymentWebSpreadsheet([parent], 'all');
    expect(spreadsheetRowCount(data)).toBe(5); expect(data.summary.count).toBe(2); expect(data.summary.saleCents).toBe(5000);
  });
  it('retains blank brand, dates and account cells and explains missing data', () => {
    const doc = paymentDocument(); doc.items[0].brand_name = ''; doc.installment_schedule!.forEach(row => row.due_date = '');
    const data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(spreadsheetRow(data, 0)[2]).toBe(''); expect(spreadsheetRow(data, 0)[5]).toBe(''); expect(spreadsheetRow(data, 0)[7]).toBe('');
    expect(data.notices!.join(' ')).toContain('004703'); expect(data.notices!.join(' ')).toContain('sem vencimento');
    expect(spreadsheetClipboard(data, { top: 0, bottom: 0, left: 0, right: 8 }, false).tsv.split('\t').length).toBe(9);
  });
  it('copies Brazilian monetary numbers, due dates and zero-prefixed codes in the correct positions', () => {
    const data = manualPaymentWebSpreadsheet([paymentDocument()], 'all');
    const copied = spreadsheetClipboard(data, { top: 0, bottom: 2, left: 0, right: 8 }, true);
    expect(copied.tsv.split('\n')[1]).toBe('MARIA\t004703\tMarca A\t40,00\t1° PARCELA\t10/01/2027\tABERTO\t\t40,00');
    expect(copied.tsv.split('\n').every(row => row.split('\t').length === 9)).toBeTrue();
    expect(copied.html).toContain("mso-number-format:'dd/mm/yyyy'"); expect(copied.html).not.toContain('NaN');
    expect(copied.html).toContain('>004703</td>'); expect(copied.html).toContain('>10/01/2027</td>');
    expect(spreadsheetDateSerial('2027-01-10')).toBe(46397);
  });
  it('preserves leap years, January 31 and legacy empty dates without timezone conversion', () => {
    const doc = paymentDocument(); doc.installment_schedule!.forEach((row, index) => row.due_date = ['2028-01-31', '2028-02-29', '2028-03-31'][index]);
    const data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(spreadsheetClipboard(data, { top: 0, bottom: 2, left: 5, right: 5 }, false).tsv).toBe('31/01/2028\n29/02/2028\n31/03/2028');
    expect(spreadsheetDateSerial('1900-01-01')).toBe(1); expect(spreadsheetDateSerial('1900-02-28')).toBe(59); expect(spreadsheetDateSerial('1900-03-01')).toBe(61);
    expect(spreadsheetDateSerial('2027-02-29')).toBeUndefined(); expect(spreadsheetDateSerial('')).toBeUndefined();
  });
  it('neutralizes formula-like customer and brand names while keeping currency numeric', () => {
    const doc = paymentDocument(); doc.customer_name = '=BAD()'; doc.items[0].brand_name = '@BAD';
    const data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(spreadsheetClipboard(data, { top: 0, bottom: 0, left: 0, right: 4 }, false).tsv).toBe("'=BAD()\t004703\t'@BAD\t40,00\t1° PARCELA");
  });
  it('rejects absent payment metadata, invalid allocations or schedules instead of guessing installment values', () => {
    const doc = paymentDocument(); doc.payment_data_included = false; expect(() => manualPaymentWebSpreadsheet([doc], 'all')).toThrowError(/indisponíveis/);
    doc.payment_data_included = true; doc.items[0].payment_allocation!.base_cents++; expect(() => manualPaymentWebSpreadsheet([doc], 'all')).toThrowError(/inconsistentes/);
    doc.items[0].payment_allocation!.base_cents--; doc.installment_schedule![0].amount_cents++; expect(() => manualPaymentWebSpreadsheet([doc], 'all')).toThrowError(/divergem/);
  });
  it('has an empty state without requiring payment metadata on an empty order', () => {
    const doc = paymentDocument(); doc.items = []; delete doc.payment_data_included;
    const data = manualPaymentWebSpreadsheet([doc], 'all'); expect(spreadsheetRowCount(data)).toBe(0); expect(data.summary.saleCents).toBe(0);
    expect(spreadsheetClipboard(data, { top: 0, bottom: 0, left: 0, right: 8 }, true).tsv).toBe('');
  });
  it('refuses to silently round cents when aggregated values exceed safe integer precision', () => {
    const doc = paymentDocument(8000000000000000, 1); doc.items.push({ ...doc.items[0], id: 'i2' });
    doc.installment_schedule![0].amount_cents *= 2;
    expect(() => manualPaymentWebSpreadsheet([doc], 'all')).toThrowError(/precisão/);
  });
  it('expands 360,000 logical rows without creating hundreds of thousands of arrays', () => {
    const doc = paymentDocument(36000, 360); doc.items = Array.from({ length: 1000 }, (_, index) => ({ ...doc.items[0], id: `i${index}` }));
    doc.total_sale_price_cents = 36000000; doc.installment_schedule!.forEach(row => row.amount_cents = 100000);
    const data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(spreadsheetRowCount(data)).toBe(360000); expect(data.rows.length).toBe(0);
    expect(spreadsheetRow(data, 359999).slice(3, 5)).toEqual([100, '360° PARCELA']); expect(data.summary.count).toBe(1000);
  });
  it('matches the requested EAN example using the sale price rather than the purchase cost', () => {
    const doc = paymentDocument(17346);
    doc.customer_name = 'VANESSA INAMARA';
    Object.assign(doc.items[0], { barcode: '7900461004704', brand_name: 'UPBABY', cost_price_cents: 12390 });
    doc.installment_schedule!.forEach((row, index) => row.due_date = ['2026-12-20', '2027-01-20', '2027-02-20'][index]);
    const data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(data.columns.map(column => column.kind)).toEqual(['text', 'text', 'text', 'money', 'text', 'date', 'text', 'text', 'money']);
    expect(spreadsheetClipboard(data, { top: 0, bottom: 2, left: 0, right: 8 }, false).tsv).toBe([
      'VANESSA INAMARA\t7900461004704\tUPBABY\t57,82\t1° PARCELA\t20/12/2026\tABERTO\t\t57,82',
      'VANESSA INAMARA\t7900461004704\tUPBABY\t57,82\t2° PARCELA\t20/01/2027\tABERTO\t\t57,82',
      'VANESSA INAMARA\t7900461004704\tUPBABY\t57,82\t3° PARCELA\t20/02/2027\tABERTO\t\t57,82'
    ].join('\n'));
    expect(data.summary.saleCents).toBe(17346); expect(data.summaryItems![3].value).toBe(17346);
    expect(data.notices).toEqual([]);
  });
  it('preserves a zero-prefixed EAN as text in the clipboard', () => {
    const doc = paymentDocument(); doc.items[0].barcode = ' 0123456789012 ';
    const copied = spreadsheetClipboard(manualPaymentWebSpreadsheet([doc], 'all'), { top: 0, bottom: 0, left: 1, right: 1 }, false);
    expect(copied.tsv).toBe('0123456789012'); expect(copied.html).toContain('>0123456789012</td>');
    expect(copied.html).toContain('x:str'); expect(copied.html).not.toContain('x:num');
  });
  it('falls back to the product code with a notice when EAN is absent and preserves an empty identifier', () => {
    const doc = paymentDocument(); doc.items[0].barcode = ' ';
    let data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(spreadsheetRow(data, 0)[1]).toBe('004703'); expect(data.notices!.join(' ')).toContain('1 unidade(s) sem EAN');
    doc.items[0].code = ''; data = manualPaymentWebSpreadsheet([doc], 'all');
    expect(spreadsheetRow(data, 0)[1]).toBe('');
  });
});
