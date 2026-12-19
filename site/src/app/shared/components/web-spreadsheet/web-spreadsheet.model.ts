export interface SpreadsheetColumn {
  label: string;
  kind: 'text' | 'money' | 'percent' | 'date';
  width: number;
}
export type SpreadsheetCell = string | number;
export interface SpreadsheetSummary {
  count: number;
  costCents: number;
  csvCents: number;
  saleCents: number;
  scope: string;
}
export interface WebSpreadsheetData {
  columns: SpreadsheetColumn[];
  /** Money is integer cents, percent is the saved percentage, dates are ISO YYYY-MM-DD. */
  rows: SpreadsheetCell[][];
  summary: SpreadsheetSummary;
  title?: string;
  summaryItems?: SpreadsheetMetric[];
  notices?: string[];
  /** Optional read-only source for large expanded datasets. */
  rowSource?: { readonly length: number; rowAt(index: number): SpreadsheetCell[] };
}
export interface SpreadsheetMetric { label: string; value: string | number; kind: 'count' | 'money' | 'text'; positive?: boolean; }
export function spreadsheetRowCount(data: WebSpreadsheetData): number { return data.rowSource?.length ?? data.rows.length; }
export function spreadsheetRow(data: WebSpreadsheetData, index: number): SpreadsheetCell[] { return data.rowSource ? data.rowSource.rowAt(index) : data.rows[index]; }
export interface CellRange { top: number; bottom: number; left: number; right: number; }

const decimal = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2, useGrouping: false });
const percent = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 2, useGrouping: false });
export function spreadsheetCellText(value: SpreadsheetCell, column: SpreadsheetColumn): string {
  if (value === '') return '';
  if (column.kind === 'money') return decimal.format(Number(value) / 100);
  if (column.kind === 'percent') return `${percent.format(Number(value))}%`;
  if (column.kind === 'date') return /^\d{4}-\d{2}-\d{2}$/.test(String(value)) ? String(value).split('-').reverse().join('/') : String(value);
  return String(value);
}

export function spreadsheetDateSerial(value: SpreadsheetCell): number | undefined {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(String(value));
  if (!match) return undefined;
  const year = Number(match[1]), month = Number(match[2]), day = Number(match[3]);
  if (year < 1900 || year > 9999) return undefined;
  const date = new Date(Date.UTC(year, month - 1, day));
  if (date.getUTCFullYear() !== year || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return undefined;
  const serial = (date.getTime() - Date.UTC(1899, 11, 30)) / 86400000;
  return serial < 61 ? serial - 1 : serial;
}

function safeText(value: string): string {
  // Embedded separators must never create extra cells or rows on paste.
  const text = value.replace(/[\t\r\n\u0000]/g, ' ');
  return /^[\s\u0000-\u001f]*[=+\-@]/.test(text) ? "'" + text : text;
}
function escapeHtml(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

/** Both clipboard representations are built from data, never from the rendered grid. */
export function spreadsheetClipboard(data: WebSpreadsheetData, range: CellRange, includeHeaders: boolean): { tsv: string; html: string } {
  const rowCount = spreadsheetRowCount(data);
  if (!rowCount || !data.columns.length) return { tsv: '', html: '' };
  const left = Math.max(0, range.left), right = Math.min(data.columns.length - 1, range.right);
  const lines: string[] = [], htmlRows: string[] = [];
  const append = (cells: string[], header: boolean, raw?: SpreadsheetCell[]) => {
    const safeCells = cells.map((text, index) => header || ['text', 'date'].includes(data.columns[left + index].kind) ? safeText(text) : text);
    lines.push(safeCells.join('\t'));
    htmlRows.push('<tr>' + cells.map((text, index) => {
      const column = data.columns[left + index];
      const serial = !header && column.kind === 'date' ? spreadsheetDateSerial(raw![index]) : undefined;
      const numeric = !header && text !== '' && (column.kind === 'money' || column.kind === 'percent' || serial !== undefined);
      // Excel understands mso-number-format; Sheets reads data-sheets-value.
      // Keep TSV as text/plain and provide typed HTML as an additional representation.
      const number = numeric ? (serial ?? Number(raw![index]) / 100) : undefined;
      // Sheets gets a formatted date string rather than an unformatted serial.
      const type = escapeHtml(JSON.stringify(numeric && column.kind !== 'date' ? { 1: 3, 3: number } : { 1: 2, 2: safeText(text) }));
      const format = numeric ? (column.kind === 'date' ? 'dd/mm/yyyy' : column.kind === 'money' ? '0.00' : '0.##%') : '\\@';
      const tag = header ? 'th' : 'td';
      return `<${tag} style="mso-number-format:'${format}'" data-sheets-value="${type}"${numeric ? ` x:num="${number}" sdval="${number}" sdnum="1033;0;${format}"` : ' x:str sdnum="1033;0;@"'}>${escapeHtml(safeCells[index])}</${tag}>`;
    }).join('') + '</tr>');
  };
  if (includeHeaders) append(data.columns.slice(left, right + 1).map(column => column.label), true);
  for (let row = Math.max(0, range.top); row <= Math.min(rowCount - 1, range.bottom); row++) {
    const raw = spreadsheetRow(data, row).slice(left, right + 1);
    append(data.columns.slice(left, right + 1).map((column, index) => spreadsheetCellText(raw[index] ?? '', column)), false, raw);
  }
  return { tsv: lines.join('\n'), html: '<table xmlns:x="urn:schemas-microsoft-com:office:excel">' + htmlRows.join('') + '</table>' };
}
