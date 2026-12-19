import { ManualOrderDocument } from '../../../core/services/manual-orders.service';
import { displayDueDate, documentInstallments, installmentLines } from './installment-schedule';

export type ManualFileExportFormat = 'xls' | 'csv' | 'pdf';
export type ManualExportFormat = ManualFileExportFormat | 'WEB_SPREADSHEET' | 'WEB_SPREADSHEET_PAYMENT';
export type ManualPdfLayout = 'normal' | 'a4';
type ExportCell = string | number;

export function combineManualOrders(documents: ManualOrderDocument[]): ManualOrderDocument {
  const orders = documents.filter(doc => doc.items.length > 0);
  if (!orders.length) throw new Error('Nenhum item encontrado para exportar.');
  if (orders.length === 1) return orders[0];
  return {
    ...orders[0], order_id: '', order_name: 'Todos os pedidos', orders,
    items: orders.flatMap(order => order.items),
    total_sale_price_cents: orders.reduce((total, order) => total + order.total_sale_price_cents, 0)
  };
}

export function installmentValues(total: number, count: number): number[] {
  const base = Math.floor(total / count), remainder = total % count;
  return Array.from({ length: count }, (_, index) => base + (index < remainder ? 1 : 0));
}

export function exportRows(doc: ManualOrderDocument): ExportCell[][] {
  if (doc.orders?.length) {
    return [...doc.orders.flatMap(order => [...exportRows(order), []]), ['TOTAL DE TODOS OS PEDIDOS (R$)', doc.total_sale_price_cents / 100]];
  }
  const rows: ExportCell[][] = [
    [doc.export_scope === 'selected' ? 'Mundo Colore — Itens selecionados do pedido' : 'Mundo Colore — Pedido completo'], ['Cliente', doc.customer_name], ['Bairro', doc.neighborhood],
    ['Pedido', doc.order_name], ['Emitido em', new Date(doc.created_at).toLocaleString('pt-BR')], [],
    ['Item', 'Descrição', 'Roupa', 'Cor', 'Tamanho', 'Código de barras', 'Quantidade', 'Conferência', 'Venda (R$)']
  ];
  doc.items.forEach((item, index) => rows.push([
    index + 1, item['description'] || 'Descrição não cadastrada', item.code, item.color, item.size,
    item['barcode'] || '', 1, item.bipado ? 'Bipado' : 'Não bipado', (item.sale_price_cents || 0) / 100
  ]));
  const payments = documentInstallments(doc), dated = payments.some(row => !!row.due_date);
  rows.push([], ['VALOR TOTAL (R$)', doc.total_sale_price_cents / 100], dated ? ['VALOR PARCELA', 'Valor (R$)', 'Vencimento'] : ['VALOR PARCELA']);
  payments.forEach(row => rows.push(dated ? [`${row.number}ª`, row.amount_cents / 100, displayDueDate(row.due_date)] : [`${row.number}X`, row.amount_cents / 100]));
  return rows;
}

// Protect text cells from being interpreted as formulas when a CSV is opened
// in Excel. XLS cells are written with explicit string/number types by SheetJS.
export function csvContent(rows: ExportCell[][]): string {
  return '\ufeff' + rows.map(row => row.map(value => {
    let text = typeof value === 'number' ? String(value).replace('.', ',') : String(value ?? '');
    if (typeof value === 'string' && /^[\s\u0000-\u001f]*[=+\-@]/.test(text)) text = "'" + text;
    return '"' + text.replace(/"/g, '""') + '"';
  }).join(';')).join('\r\n');
}

function download(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob), anchor = document.createElement('a');
  anchor.href = url; anchor.download = name; document.body.appendChild(anchor); anchor.click(); anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export async function exportManualOrder(doc: ManualOrderDocument, format: ManualFileExportFormat, layout: ManualPdfLayout = 'normal'): Promise<void> {
  const name = `${doc.customer_name}-${doc.order_name}`.replace(/[^\p{L}\p{N}._-]+/gu, '-').slice(0, 120) || 'pedido';
  if (format === 'csv') {
    download(new Blob([csvContent(exportRows(doc))], { type: 'text/csv;charset=utf-8' }), `${name}.csv`);
    return;
  }
  if (format === 'xls') {
    const XLSX = await import('xlsx');
    const rows = exportRows(doc), sheet = XLSX.utils.aoa_to_sheet(rows);
    sheet['!cols'] = [8, 50, 18, 16, 12, 24, 12, 18, 18].map(wch => ({ wch }));
    // BIFF8: a real .xls workbook, including numeric currency cells.
    rows.forEach((values, row) => {
      if (values.length === 9 && typeof values[8] === 'number') {
        sheet[XLSX.utils.encode_cell({ r: row, c: 8 })].z = '"R$" #,##0.00';
      }
    });
    const book = XLSX.utils.book_new(); XLSX.utils.book_append_sheet(book, sheet, 'Pedido');
    const bytes = XLSX.write(book, { bookType: 'biff8', type: 'array' });
    download(new Blob([bytes], { type: 'application/vnd.ms-excel' }), `${name}.xls`);
    return;
  }
  download(await createManualOrderPdf(doc, layout), `${name}.pdf`);
}

export async function createManualOrderPdf(doc: ManualOrderDocument, layout: ManualPdfLayout = 'normal'): Promise<Blob> {
  if (layout === 'a4') {
    const { createManualOrderA4Pdf } = await import('./manual-order-a4-pdf');
    return createManualOrderA4Pdf(doc);
  }
  const { jsPDF } = await import('jspdf');
  // The receipt follows the thermal model: customer, neighborhood, order,
  // description and variant, barcode, sale price, total and installments.
  const pdf = new jsPDF({ unit: 'mm', format: [80, 297], compress: true });
  let y = 8;
  let currentOrderName = doc.order_name;
  const money = (cents: number) => (cents / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' });
  const newPage = () => {
    pdf.addPage(); y = 8;
    pdf.setFont('helvetica', 'bold'); pdf.setFontSize(9);
    for (const text of pdf.splitTextToSize(`${doc.customer_name} - ${currentOrderName}`, 68) as string[]) {
      pdf.text(text, 6, y); y += 4;
    }
    y += 4;
  };
  const height = (value: string, size: number, bold = false): number => {
    pdf.setFont('helvetica', bold ? 'bold' : 'normal'); pdf.setFontSize(size);
    return pdf.splitTextToSize(value || ' ', 68).length * size * .45;
  };
  const line = (value: string, size = 10, bold = false) => {
    pdf.setFont('helvetica', bold ? 'bold' : 'normal'); pdf.setFontSize(size);
    const lines: string[] = pdf.splitTextToSize(value || ' ', 68);
    const step = size * .45;
    for (const text of lines) {
      if (y + step > 283) newPage();
      pdf.setFont('helvetica', bold ? 'bold' : 'normal'); pdf.setFontSize(size);
      pdf.text(text, 6, y); y += step;
    }
  };
  line(doc.customer_name, 18, true); line(doc.neighborhood); y += 4;
  const orders = doc.orders || [doc];
  orders.forEach((order, orderIndex) => {
    currentOrderName = order.order_name;
    if (orderIndex > 0) { y += 8; if (y + 35 > 283) newPage(); }
    line(order.order_name, 12, true); y += 4;
    if (order.export_scope === 'selected') { line('ITENS SELECIONADOS', 10, true); y += 4; }
    order.items.forEach((item, index) => {
      const description = `${index + 1}. ${item['description'] || 'Descrição não cadastrada'}`;
      const variant = `ROUPA: ${item.code}  COR: ${item.color}  TAM: ${item.size}`;
      const barcode = item['barcode'] || 'Código de barras não informado';
      const price = money(item.sale_price_cents || 0);
      const blockHeight = height(description, 10, true) + height(variant, 9) + height(barcode, 10) + height(price, 12, true) + 9;
      if (y + blockHeight > 283 && blockHeight < 240) newPage();
      line(description, 10, true); line(variant, 9);
      y += 2; line(barcode); y += 2; line(price, 12, true); y += 5;
    });
    if (y + 45 > 283) newPage();
    line('VALOR TOTAL', 12, true); line(money(order.total_sale_price_cents), 14, true); y += 5;
    line('VALOR PARCELA', 12, true);
    installmentLines(order).forEach(value => line(value, 11, true));
  });
  if (orders.length > 1) {
    y += 8; if (y + 22 > 283) newPage();
    line('TOTAL DE TODOS OS PEDIDOS', 12, true); line(money(doc.total_sale_price_cents), 14, true);
  }
  y += 4; line(new Date(doc.created_at).toLocaleString('pt-BR'), 8);
  const pageCount = pdf.getNumberOfPages();
  for (let page = 1; page <= pageCount; page++) {
    pdf.setPage(page); pdf.setFont('helvetica', 'normal'); pdf.setFontSize(7);
    pdf.text(`${page} / ${pageCount}`, 74, 291, { align: 'right' });
  }
  return pdf.output('blob');
}
