import { ManualOrderDocument } from '../../../core/services/manual-orders.service';
import { ManualExportScope } from '../../../core/services/manual-order-export-data.service';
import { SpreadsheetColumn, WebSpreadsheetData } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';

const columns: SpreadsheetColumn[] = [
  { label: 'Pedido', kind: 'text', width: 130 },
  { label: 'Roupa', kind: 'text', width: 110 },
  { label: 'Cor', kind: 'text', width: 110 },
  { label: 'Tamanho', kind: 'text', width: 95 },
  { label: 'Conferência', kind: 'text', width: 130 },
  { label: 'Preço de custo', kind: 'money', width: 135 },
  { label: 'Valor do CSV', kind: 'money', width: 130 },
  { label: 'Valor planilha', kind: 'text', width: 125 },
  { label: 'Spread', kind: 'percent', width: 95 },
  { label: 'Valor de venda', kind: 'money', width: 140 }
];
export function manualWebSpreadsheet(documents: ManualOrderDocument[], scope: ManualExportScope): WebSpreadsheetData {
  const data: WebSpreadsheetData = {
    columns: columns.map(column => ({ ...column })), rows: [],
    summary: { count: 0, costCents: 0, csvCents: 0, saleCents: 0,
      scope: { all: 'Pedido completo', selected: 'Apenas itens selecionados', filtered: 'Apenas itens dos filtros' }[scope] }
  };
  const append = (doc: ManualOrderDocument) => {
    if (doc.orders?.length) { doc.orders.forEach(append); return; }
    doc.items.forEach(item => {
      const cost = item.cost_price_cents || 0, csv = item.value_cents || 0, sale = item.sale_price_cents || 0;
      data.rows.push([doc.order_name, item.code ?? '', item.color ?? '', item.size ?? '', item.bipado ? 'Bipado' : 'Não bipado',
        cost, csv, item.use_csv_price ? 'Sim' : 'Não', item.spread_percent || 0, sale]);
      data.summary.count++; data.summary.costCents += cost; data.summary.csvCents += csv; data.summary.saleCents += sale;
    });
  };
  documents.forEach(append);
  return data;
}
