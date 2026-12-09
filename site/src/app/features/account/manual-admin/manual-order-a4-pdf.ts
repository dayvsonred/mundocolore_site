import { ManualOrderDocument } from '../../../core/services/manual-orders.service';
import { installmentLines } from './installment-schedule';

// Presentation only: item prices and document totals are authoritative API
// values, shared with the Normal layout and spreadsheet exports.
export async function createManualOrderA4Pdf(doc: ManualOrderDocument): Promise<Blob> {
  const { jsPDF } = await import('jspdf');
  const pdf = new jsPDF({ unit: 'mm', format: 'a4', orientation: 'portrait', compress: true });
  const margin = 16, width = 178, bottom = 278;
  const columns = [9, 49, 18, 20, 13, 31, 10, 28];
  const headings = ['Item', 'Descrição', 'Roupa', 'Cor', 'Tam.', 'Cód. de barras', 'Qtd.', 'Venda'];
  const money = (cents: number) => (cents / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' });
  let y = margin, orderName = doc.order_name;

  const text = (value: string, size: number, bold = false, gap = 2) => {
    pdf.setFont('helvetica', bold ? 'bold' : 'normal'); pdf.setFontSize(size);
    const lines: string[] = pdf.splitTextToSize(value || ' ', width);
    const step = size * .45;
    for (const line of lines) { pdf.text(line, margin, y + step); y += step; }
    y += gap;
  };
  const tableHeader = () => {
    pdf.setFillColor(238, 234, 246); pdf.rect(margin, y, width, 12, 'F');
    pdf.setTextColor(61, 45, 84); pdf.setFont('helvetica', 'bold'); pdf.setFontSize(9);
    let x = margin;
    headings.forEach((heading, col) => { pdf.text(heading, x + 2, y + 7.5); x += columns[col]; });
    pdf.setTextColor(35, 39, 47); y += 12;
  };
  const newPage = (withTable: boolean) => {
    pdf.addPage(); y = margin;
    pdf.setTextColor(103, 65, 145); text('MUNDO COLORE', 10, true, 3);
    pdf.setTextColor(35, 39, 47); text(doc.customer_name, 11, true, 1); text(orderName, 10, false, 5);
    if (withTable) tableHeader();
  };
  const ensure = (height: number, withTable = false) => { if (y + height > bottom) newPage(withTable); };

  pdf.setTextColor(103, 65, 145); text('MUNDO COLORE', 11, true, 4);
  pdf.setTextColor(35, 39, 47); text(doc.customer_name, 19, true, 3);
  if (doc.neighborhood) text(`Bairro: ${doc.neighborhood}`, 10, false, 2);
  pdf.setTextColor(92, 96, 104); text(`Emitido em ${new Date(doc.created_at).toLocaleString('pt-BR')}`, 9, false, 8);
  pdf.setTextColor(35, 39, 47);

  const orders = doc.orders || [doc];
  for (let orderIndex = 0; orderIndex < orders.length; orderIndex++) {
    const order = orders[orderIndex]; orderName = order.order_name;
    if (orderIndex > 0) y += 12;
    // Reserve the order heading, table header and one generously spaced row.
    pdf.setFont('helvetica', 'bold'); pdf.setFontSize(13);
    const headingHeight = pdf.splitTextToSize(orderName, width).length * 6 + 42;
    ensure(headingHeight);
    text(orderName, 13, true, 3);
    text(order.export_scope === 'selected' ? 'ITENS SELECIONADOS DO PEDIDO' : 'PRODUTOS DO PEDIDO', 9, false, 6);
    tableHeader();

    for (let index = 0; index < order.items.length; index++) {
      const item = order.items[index];
      const values = [String(index + 1), item['description'] || 'Descrição não cadastrada', item.code || '',
        item.color || '', item.size || '', item['barcode'] || 'Não informado', '1', money(item.sale_price_cents || 0)];
      pdf.setFont('helvetica', 'normal'); pdf.setFontSize(9.5);
      const wrapped = values.map((value, col): string[] => pdf.splitTextToSize(value, columns[col] - 5));
      const lineCount = Math.max(...wrapped.map(lines => lines.length)), step = 4.7, padding = 3.5;
      const fullHeight = Math.max(18, lineCount * step + 2 * padding);
      // Keep ordinary items together. Exceptionally long descriptions may span
      // pages, with the customer/order and table headings repeated each time.
      if (fullHeight <= 185) ensure(fullHeight, true);
      let offset = 0;
      while (offset < lineCount) {
        ensure(18, true);
        const capacity = Math.max(1, Math.floor((bottom - y - 2 * padding) / step));
        const count = Math.min(capacity, lineCount - offset), rowHeight = Math.max(18, count * step + 2 * padding);
        pdf.setFillColor(index % 2 === 0 ? 250 : 255, index % 2 === 0 ? 249 : 255, index % 2 === 0 ? 252 : 255);
        pdf.rect(margin, y, width, rowHeight, 'F');
        pdf.setDrawColor(220, 219, 225); pdf.setLineWidth(.2);
        pdf.line(margin, y + rowHeight, margin + width, y + rowHeight);
        pdf.setTextColor(35, 39, 47); pdf.setFont('helvetica', 'normal'); pdf.setFontSize(9.5);
        let x = margin;
        wrapped.forEach((lines, col) => {
          lines.slice(offset, offset + count).forEach((line, n) => {
            pdf.text(line, col === 7 ? x + columns[col] - 2.5 : x + 2.5, y + padding + 3.2 + n * step, { align: col === 7 ? 'right' : 'left' });
          });
          x += columns[col];
        });
        y += rowHeight; offset += count;
        if (offset < lineCount) newPage(true);
      }
    }

    const installments = installmentLines(order), cols = 1;
    pdf.setFont('helvetica', 'normal'); pdf.setFontSize(10);
    const paymentRows: string[][][] = [];
    for (let index = 0; index < installments.length; index += cols) paymentRows.push(installments.slice(index,index+cols).map(value => pdf.splitTextToSize(value,width/cols-5)));
    const heights = paymentRows.map(row => Math.max(8,Math.max(...row.map(lines=>lines.length))*5+3));
    const summaryHeight = 32 + heights.reduce((total,value)=>total+value,0);
    y += 7; ensure(summaryHeight <= 190 ? summaryHeight : 48);
    pdf.setFillColor(242, 239, 248); pdf.roundedRect(margin, y, width, 18, 2, 2, 'F');
    pdf.setTextColor(61, 45, 84); pdf.setFont('helvetica', 'bold'); pdf.setFontSize(11);
    pdf.text('TOTAL DO PEDIDO', margin + 5, y + 11);
    pdf.setFontSize(16); pdf.text(money(order.total_sale_price_cents), margin + width - 5, y + 11, { align: 'right' });
    y += 24; pdf.setTextColor(35, 39, 47);
    text(`Parcelamento: ${order.installments} parcela(s)`, 10, true, 3);
    paymentRows.forEach((row,index) => {
      if (y + heights[index] > bottom) {
        newPage(false); text(`Parcelamento: ${order.installments} parcela(s) - continuação`, 10, true, 3);
      }
      pdf.setFont('helvetica', 'normal'); pdf.setFontSize(10);
      row.forEach((lines,col) => lines.forEach((value,line) => pdf.text(value,margin+col*width/cols,y+5+line*5)));
      y += heights[index];
    });
  }
  if (orders.length > 1) {
    y += 10; ensure(26);
    text('TOTAL DE TODOS OS PEDIDOS', 11, true, 3);
    text(money(doc.total_sale_price_cents), 18, true, 0);
  }
  const pages = pdf.getNumberOfPages();
  for (let page = 1; page <= pages; page++) {
    pdf.setPage(page); pdf.setDrawColor(225, 225, 230); pdf.line(margin, 285, margin + width, 285);
    pdf.setFont('helvetica', 'normal'); pdf.setFontSize(8); pdf.setTextColor(100, 100, 108);
    pdf.text('Mundo Colore', margin, 291); pdf.text(`${page} / ${pages}`, margin + width, 291, { align: 'right' });
  }
  return pdf.output('blob');
}
