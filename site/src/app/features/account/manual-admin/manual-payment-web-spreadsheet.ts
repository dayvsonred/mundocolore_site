import { ManualOrderDocument, ManualRecord } from '../../../core/services/manual-orders.service';
import { ManualExportScope } from '../../../core/services/manual-order-export-data.service';
import { SpreadsheetCell, SpreadsheetColumn, WebSpreadsheetData } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';

const columns: SpreadsheetColumn[] = [
  { label: 'Cliente', kind: 'text', width: 200 },
  { label: 'N° NF', kind: 'text', width: 155 },
  { label: 'Marca', kind: 'text', width: 150 },
  { label: 'Custo', kind: 'money', width: 120 },
  { label: 'Parcela', kind: 'text', width: 140 },
  { label: 'Data', kind: 'date', width: 115 },
  { label: 'Situacao', kind: 'text', width: 110 },
  { label: 'Conta', kind: 'text', width: 120 },
  { label: 'Valor Real', kind: 'money', width: 120 }
];
interface PaymentBlock { start: number; end: number; document: ManualOrderDocument; item: ManualRecord; }

/** Allocation and due dates are authoritative API data. Rows are expanded only
 * when rendered/copied, so 360 installments do not multiply memory consumption. */
export function manualPaymentWebSpreadsheet(documents: ManualOrderDocument[], scope: ManualExportScope): WebSpreadsheetData {
  const data: WebSpreadsheetData = {
    title: 'Planilha de pagamento do pedido', columns: columns.map(column => ({ ...column })), rows: [],
    summary: { count: 0, costCents: 0, csvCents: 0, saleCents: 0,
      scope: { all: 'Pedido completo', selected: 'Apenas itens selecionados', filtered: 'Apenas itens dos filtros' }[scope] }
  };
  const blocks: PaymentBlock[] = [], missingBrands = new Set<string>();
  let rowCount = 0, undatedCount = 0, allocatedTotal = 0, missingBrandCount = 0, missingBarcodeCount = 0;
  const append = (doc: ManualOrderDocument): void => {
    if (doc.orders?.length) { doc.orders.forEach(append); return; }
    if (!doc.items.length) return;
    if (!doc.payment_data_included || !Number.isInteger(doc.installments) || doc.installments < 1 || doc.installments > 360 || doc.installment_schedule?.length !== doc.installments) {
      throw new Error('Dados de pagamento indisponíveis. Atualize o sistema e gere a exportação novamente.');
    }
    const installmentTotals = Array.from({ length: doc.installments }, () => 0);
    doc.items.forEach(item => {
      const allocation = item.payment_allocation, sale = item.sale_price_cents ?? 0;
      if (!allocation || ![allocation.base_cents, allocation.extra_cents, allocation.extra_start, sale].every(Number.isSafeInteger) ||
        allocation.base_cents < 0 || allocation.extra_cents < 0 || allocation.extra_cents >= doc.installments || allocation.extra_start < 0 || allocation.extra_start >= doc.installments ||
        allocation.base_cents * doc.installments + allocation.extra_cents !== sale) {
        throw new Error('As parcelas de um item estão inconsistentes. Atualize a consulta antes de exportar.');
      }
      for (let installment = 0; installment < doc.installments; installment++) {
        installmentTotals[installment] += allocation.base_cents + ((installment - allocation.extra_start + doc.installments) % doc.installments < allocation.extra_cents ? 1 : 0);
      }
      blocks.push({ start: rowCount, end: rowCount + doc.installments, document: doc, item }); rowCount += doc.installments;
      data.summary.count++; data.summary.saleCents += sale; allocatedTotal += allocation.base_cents * doc.installments + allocation.extra_cents;
      if (!Number.isSafeInteger(data.summary.saleCents) || !Number.isSafeInteger(allocatedTotal)) {
        throw new Error('O valor total excede a precisão suportada. Exporte um conjunto menor de itens.');
      }
      if (!item.brand_name?.trim()) { missingBrands.add(item.code || '(sem código)'); missingBrandCount++; }
      if (!item.barcode?.trim()) missingBarcodeCount++;
      if (doc.installment_schedule!.some(installment => !installment.due_date)) undatedCount++;
    });
    if (doc.installment_schedule.some((installment, index) => installment.number !== index + 1 || installment.amount_cents !== installmentTotals[index])) {
      throw new Error('As parcelas dos itens divergem do total do pedido. Atualize a consulta antes de exportar.');
    }
  };
  documents.forEach(append);
  data.rowSource = {
    length: rowCount,
    rowAt(index: number): SpreadsheetCell[] {
      if (!Number.isInteger(index) || index < 0 || index >= rowCount) return [];
      let left = 0, right = blocks.length - 1;
      while (left < right) { const middle = Math.floor((left + right) / 2); if (blocks[middle].end <= index) left = middle + 1; else right = middle; }
      const { document: doc, item, start } = blocks[left], installment = index - start, allocation = item.payment_allocation!;
      const amount = allocation.base_cents + ((installment - allocation.extra_start + doc.installments) % doc.installments < allocation.extra_cents ? 1 : 0);
      return [doc.customer_name, item.barcode?.trim() || item.code || '', item.brand_name ?? '', amount, `${installment + 1}° PARCELA`,
        doc.installment_schedule![installment].due_date, 'ABERTO', '', amount];
    }
  };
  data.summaryItems = [
    { label: 'Unidades exportadas', value: data.summary.count, kind: 'count' },
    { label: 'Linhas de pagamento', value: rowCount, kind: 'count' },
    { label: 'Valor total de venda dos itens', value: data.summary.saleCents, kind: 'money', positive: true },
    { label: 'Total das parcelas', value: allocatedTotal, kind: 'money' },
    { label: 'Modalidade', value: data.summary.scope, kind: 'text' }
  ];
  data.notices = [];
  if (missingBarcodeCount) data.notices.push(`${missingBarcodeCount} unidade(s) sem EAN disponível. A coluna N° NF utiliza o código do produto nesses itens, quando disponível.`);
  if (missingBrandCount) data.notices.push(`${missingBrandCount} unidade(s) sem marca identificada no cadastro: ${[...missingBrands].slice(0, 10).join(', ')}${missingBrands.size > 10 ? '…' : ''}. A coluna Marca ficou vazia nesses itens.`);
  if (undatedCount) data.notices.push(`${undatedCount} unidade(s) com parcelas sem vencimento configurado. As datas correspondentes ficaram vazias.`);
  return data;
}
