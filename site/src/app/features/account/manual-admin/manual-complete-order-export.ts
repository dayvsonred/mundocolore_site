import type * as SheetJS from 'xlsx';
import { CompleteManualOrder } from '../../../core/services/manual-order-complete.service';
import { spreadsheetCellText, spreadsheetDateSerial, spreadsheetRow, spreadsheetRowCount, WebSpreadsheetData } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';
import { csvContent } from './manual-order-export';
import { manualPaymentWebSpreadsheet } from './manual-payment-web-spreadsheet';

export type CompleteOrderLayout = 'normal' | 'payment';

export function completeOrderSheet(order: CompleteManualOrder, layout: CompleteOrderLayout): WebSpreadsheetData {
  if (layout === 'payment') return manualPaymentWebSpreadsheet(order.documents, 'all');
  return {
    title: order.order.name, columns: [
      { label: 'Cliente', kind: 'text', width: 220 }, { label: 'Roupa', kind: 'text', width: 130 },
      { label: 'Cor', kind: 'text', width: 130 }, { label: 'Tamanho', kind: 'text', width: 100 },
      { label: 'Conferência', kind: 'text', width: 140 }, { label: 'Preço de custo', kind: 'money', width: 150 },
      { label: 'Valor de venda', kind: 'money', width: 150 }, { label: 'DANFE', kind: 'text', width: 280 }
    ],
    rows: order.items.map(item => [item.client_name, item.code, item.color, item.size, item.bipado ? 'Bipado' : 'Não bipado',
      item.cost_price_cents ?? 0, item.sale_price_cents ?? 0,
      item.invoices?.length ? item.invoices.map(note => note.cEAN || note.cProd || note['invoice_key']).join(' / ') : 'Pendente de vínculo']),
    summary: { count: order.items.length, costCents: 0, csvCents: 0, saleCents: 0, scope: 'Pedido completo — todas as clientes' }
  };
}

/** Each XLS sheet stays within Excel 2003's limit; every sheet repeats its header/filter. */
export function completeOrderWorkbook(XLSX: typeof SheetJS, data: WebSpreadsheetData): SheetJS.WorkBook {
  const book = XLSX.utils.book_new(), count = spreadsheetRowCount(data), perSheet = 65535;
  for (let start = 0; start < Math.max(1, count); start += perSheet) {
    const end = Math.min(count, start + perSheet);
    const rows = [data.columns.map(column => column.label) as (string | number)[]];
    for (let index = start; index < end; index++) {
      rows.push(spreadsheetRow(data, index).map((cell, column) => {
        if (cell === '') return '';
        const kind = data.columns[column].kind;
        return kind === 'money' ? Number(cell) / 100 : kind === 'date' ? spreadsheetDateSerial(cell) ?? String(cell) : cell;
      }));
    }
    const sheet = XLSX.utils.aoa_to_sheet(rows);
    sheet['!cols'] = data.columns.map(column => ({ wch: Math.round(column.width / 7) }));
    sheet['!autofilter'] = { ref: XLSX.utils.encode_range({ s: { r: 0, c: 0 }, e: { r: end - start, c: data.columns.length - 1 } }) };
    for (let row = 1; row < rows.length; row++) data.columns.forEach((column, col) => {
      const cell = sheet[XLSX.utils.encode_cell({ r: row, c: col })];
      if (cell?.t === 'n') cell.z = column.kind === 'money' ? '"R$" #,##0.00' : column.kind === 'date' ? 'dd/mm/yyyy' : 'General';
    });
    XLSX.utils.book_append_sheet(book, sheet, start ? `Pedido ${start / perSheet + 1}` : 'Pedido');
  }
  return book;
}

export function completeOrderCsv(data: WebSpreadsheetData): string {
  const rows = [data.columns.map(column => column.label)];
  for (let index = 0; index < spreadsheetRowCount(data); index++) {
    rows.push(spreadsheetRow(data, index).map((cell, column) => spreadsheetCellText(cell, data.columns[column])));
  }
  return csvContent(rows);
}

export async function exportCompleteOrder(order: CompleteManualOrder, layout: CompleteOrderLayout, format: 'xls' | 'csv', active = () => true): Promise<void> {
  const data = completeOrderSheet(order, layout);
  if (!spreadsheetRowCount(data)) throw new Error('Este pedido não tem itens para exportar.');
  let blob: Blob;
  if (format === 'csv') blob = new Blob([completeOrderCsv(data)], { type: 'text/csv;charset=utf-8' });
  else {
    const XLSX = await import('xlsx');
    // SpreadsheetML 2003 preserves AutoFilter; SheetJS's BIFF8 writer drops it.
    const xml = XLSX.write(completeOrderWorkbook(XLSX, data), { bookType: 'xlml', type: 'string' });
    blob = new Blob(['\ufeff', xml], { type: 'application/vnd.ms-excel;charset=utf-8' });
  }
  if (!active()) return;
  const name = `${order.order.name}-${layout === 'payment' ? 'pagamento' : 'completo'}`.replace(/[^\p{L}\p{N}._-]+/gu, '-').slice(0, 120);
  const url = URL.createObjectURL(blob), anchor = document.createElement('a');
  anchor.href = url; anchor.download = `${name || 'pedido'}.${format}`; document.body.appendChild(anchor); anchor.click(); anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
