export interface ConferenceRow {
  id: string;
  order_id: string;
  order_name: string;
  client_id: string;
  client_name: string;
  code: string;
  color: string;
  size: string;
  bipado: boolean;
  bipado_at?: string;
  reservation_id?: string;
  revision?: number;
  cost_price_cents: number;
  sale_price_cents: number;
  system_cost_price_cents: number;
  system_sale_price_cents: number;
  value_cents: number;
  use_csv_price: boolean;
  spread_percent: number;
  manual_cost: boolean;
  manual_sale: boolean;
  snapshot_saved: boolean;
  saved_at?: string;
  note?: string;
  costText: string;
  saleText: string;
}

export interface ConferencePage {
  items: ConferenceRow[];
  next_cursor: string;
  revision: number;
  saved_at: string;
}

export interface ConferenceSaveRow {
  id: string;
  source: 'order';
  cost_price_cents: number;
  sale_price_cents: number;
  manual_cost: boolean;
  manual_sale: boolean;
  note: string;
  expected_item_revision: number;
}

export interface ConferenceSaveRequest {
  rows: ConferenceSaveRow[];
  expected_revision: number;
  request_id: string;
  reason: string;
}

export interface ConferenceSaveResult {
  revision: number;
  saved_at: string;
  saved_count: number;
  item_revisions: Record<string, number>;
}

export interface ConferenceFilters {
  order: string;
  client: string;
  code: string;
  color: string;
  size: string;
  checked: string;
  csv: string;
  adjusted: string;
  costMin: string;
  costMax: string;
  saleMin: string;
  saleMax: string;
}

export type ConferenceExportScope = 'filtered' | 'all' | 'selected';
export type ConferenceSort = 'client_name' | 'order_name' | 'code' | 'cost_price_cents' | 'sale_price_cents' | 'profit';

export function emptyConferenceFilters(): ConferenceFilters {
  return { order: '', client: '', code: '', color: '', size: '', checked: 'true', csv: '', adjusted: '', costMin: '', costMax: '', saleMin: '', saleMax: '' };
}

/** Accept Brazilian money and ungrouped decimal-dot values without float rounding. */
export function conferenceMoney(value: string, maximum = 10100000000000): number | undefined {
  let text = String(value ?? '').trim().replace(/^R\$\s*/, '');
  if (/^\d{1,3}(?:\.\d{3})+(?:,\d{1,2})?$/.test(text)) text = text.replace(/\./g, '');
  if (!/^\d+(?:[.,]\d{1,2})?$/.test(text)) return undefined;
  const [whole, fraction = ''] = text.split(/[.,]/);
  const cents = Number(whole) * 100 + Number(fraction.padEnd(2, '0'));
  return Number.isSafeInteger(cents) && cents <= maximum ? cents : undefined;
}

export function conferenceMoneyText(cents: number): string {
  return `${Math.floor(cents / 100)},${String(cents % 100).padStart(2, '0')}`;
}

export function conferenceRowKey(row: Pick<ConferenceRow, 'order_id' | 'id'>): string { return `${row.order_id}/${row.id}`; }

export function conferenceSaveRow(row: ConferenceRow): ConferenceSaveRow {
  return { id: row.id, source: 'order', cost_price_cents: row.cost_price_cents, sale_price_cents: row.sale_price_cents,
    manual_cost: row.manual_cost, manual_sale: row.manual_sale, note: row.note || '', expected_item_revision: row.revision || 0 };
}

export function conferenceState(row: ConferenceRow): string { return JSON.stringify(conferenceSaveRow(row)); }

export function automaticConferenceSale(row: ConferenceRow): number {
  const base = row.use_csv_price ? row.value_cents : row.cost_price_cents;
  // Integer arithmetic matches the backend's half-up calculation. BigInt avoids
  // losing a cent for large costs/spreads; only the final cents become a number.
  const spread = Math.round(row.spread_percent * 100);
  return Number((BigInt(base) * BigInt(10000 + spread) + BigInt(5000)) / BigInt(10000));
}

export function conferenceTotals(rows: ConferenceRow[]): { cost: number; sale: number; profit: number; valid: boolean } {
  const cost = rows.reduce((sum, row) => sum + row.cost_price_cents, 0);
  const sale = rows.reduce((sum, row) => sum + row.sale_price_cents, 0);
  return { cost, sale, profit: sale - cost, valid: Number.isSafeInteger(cost) && Number.isSafeInteger(sale) && Number.isSafeInteger(sale - cost) };
}

function normalized(text: string): string { return String(text || '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLocaleLowerCase('pt-BR').trim(); }

export function filterConferenceRows(rows: ConferenceRow[], filters: ConferenceFilters): ConferenceRow[] {
  const bounds = [filters.costMin, filters.costMax, filters.saleMin, filters.saleMax].map(text => text.trim() ? conferenceMoney(text) : undefined);
  return rows.filter(row => {
    if (filters.order && row.order_id !== filters.order) return false;
    if (filters.checked && row.bipado !== (filters.checked === 'true')) return false;
    if (filters.csv && row.use_csv_price !== (filters.csv === 'true')) return false;
    if (filters.adjusted && (row.manual_cost || row.manual_sale) !== (filters.adjusted === 'true')) return false;
    if (!normalized(row.client_name).includes(normalized(filters.client)) || !normalized(row.code).includes(normalized(filters.code)) ||
      !normalized(row.color).includes(normalized(filters.color)) || !normalized(row.size).includes(normalized(filters.size))) return false;
    return (bounds[0] === undefined || row.cost_price_cents >= bounds[0]) && (bounds[1] === undefined || row.cost_price_cents <= bounds[1]) &&
      (bounds[2] === undefined || row.sale_price_cents >= bounds[2]) && (bounds[3] === undefined || row.sale_price_cents <= bounds[3]);
  });
}

export function conferenceFilterError(filters: ConferenceFilters): string {
  for (const [min, max, label] of [[filters.costMin, filters.costMax, 'custo'], [filters.saleMin, filters.saleMax, 'venda']]) {
    const lo = min.trim() ? conferenceMoney(min) : undefined, hi = max.trim() ? conferenceMoney(max) : undefined;
    if ((min.trim() && lo === undefined) || (max.trim() && hi === undefined)) return `Informe valores válidos no filtro de ${label}.`;
    if (lo !== undefined && hi !== undefined && lo > hi) return `O mínimo de ${label} não pode ser maior que o máximo.`;
  }
  return '';
}

export const conferenceHeaders = ['Contador', 'Pedido', 'Cliente', 'Código', 'Cor', 'Tamanho', 'Conferência', 'Preço de custo (R$)', 'Valor de venda (R$)', 'Lucro bruto (R$)', 'Valor planilha', 'Ajuste de custo', 'Ajuste de venda', 'Observações'];

export function conferenceExportRows(rows: ConferenceRow[]): (string | number)[][] {
  const totals = conferenceTotals(rows);
  if (!totals.valid) throw new Error('O total excede o limite de cálculo exato. Restrinja a exportação por pedido.');
  return [conferenceHeaders, ...rows.map((row, index) => [index + 1, row.order_name, row.client_name, row.code, row.color, row.size,
    row.bipado ? 'Bipado' : 'Não bipado', row.cost_price_cents / 100, row.sale_price_cents / 100, (row.sale_price_cents - row.cost_price_cents) / 100,
    row.use_csv_price ? 'Sim' : 'Não', row.manual_cost ? 'Sim' : 'Não', row.manual_sale ? 'Sim' : 'Não', row.note || '']),
    ['TOTAL', '', '', '', '', '', '', totals.cost / 100, totals.sale / 100, totals.profit / 100]];
}
