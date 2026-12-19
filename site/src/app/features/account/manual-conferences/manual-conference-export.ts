import type * as SheetJS from 'xlsx';
import { ConferenceExportScope, ConferenceFilters, ConferenceRow, conferenceExportRows, conferenceTotals } from './manual-conference.model';

export function conferenceWorkbook(XLSX: typeof SheetJS, rows: ConferenceRow[], scope: ConferenceExportScope, draft: boolean,
  filters: ConferenceFilters, emittedAt = new Date()): SheetJS.WorkBook {
  const data = conferenceExportRows(rows), sheet = XLSX.utils.aoa_to_sheet(data), last = rows.length + 1;
  rows.forEach((_row, index) => {
    sheet[`J${index + 2}`] = { t: 'n', v: data[index + 1][9] as number, f: `I${index + 2}-H${index + 2}`, z: '"R$" #,##0.00;[Red]-"R$" #,##0.00' };
  });
  ['H', 'I', 'J'].forEach(column => {
    for (let row = 2; row <= last + 1; row++) if (sheet[`${column}${row}`]) sheet[`${column}${row}`].z = '"R$" #,##0.00;[Red]-"R$" #,##0.00';
    sheet[`${column}${last + 1}`].f = `SUM(${column}2:${column}${last})`;
  });
  sheet['!cols'] = [10, 25, 32, 18, 15, 12, 18, 22, 22, 22, 18, 18, 18, 45].map(wch => ({ wch }));
  sheet['!autofilter'] = { ref: `A1:N${last}` };
  const totals = conferenceTotals(rows), book = XLSX.utils.book_new();
  XLSX.utils.book_append_sheet(book, sheet, 'Conferência');
  XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([
    ['Mundo Colore — Conferencias Manual'], ['Emitido em', emittedAt.toLocaleString('pt-BR', { timeZone: 'America/Sao_Paulo' })],
    ['Escopo', { all: 'Todos os itens', filtered: 'Itens dos filtros', selected: 'Itens selecionados' }[scope]],
    ['Situação', draft ? 'Contém alterações ainda não salvas' : 'Valores consultados dos pedidos'], ['Peças', rows.length],
    ['Total a receber (R$)', totals.sale / 100], ['Total a pagar (R$)', totals.cost / 100], ['Lucro bruto (R$)', totals.profit / 100],
    ['Filtros da tela', JSON.stringify(filters)], ['Cálculo do lucro', 'Venda menos custo. Não desconta despesas ou pagamentos realizados.']
  ]), 'Resumo');
  return book;
}
