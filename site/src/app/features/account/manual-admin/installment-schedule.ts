import { InstallmentEntry, ManualOrderDocument } from '../../../core/services/manual-orders.service';

export function displayDueDate(value: string): string { return value ? value.split('-').reverse().join('/') : ''; }

// Preview uses UTC calendar operations only. The API remains authoritative for
// dates in exported/printed documents, including pre-existing snapshots.
export function previewDueDates(start: string, fixed: boolean, count = 3): string[] {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(start)) return [];
  const first = new Date(`${start}T12:00:00Z`);
  if (!Number.isFinite(first.getTime()) || first.toISOString().slice(0, 10) !== start || first.getUTCFullYear() < 1) return [];
  return Array.from({ length: count }, (_, index) => {
    const due = new Date(first);
    if (fixed) {
      due.setUTCDate(1); due.setUTCMonth(first.getUTCMonth() + index);
      const last = new Date(due); last.setUTCMonth(last.getUTCMonth() + 1); last.setUTCDate(0);
      due.setUTCDate(Math.min(first.getUTCDate(), last.getUTCDate()));
    } else due.setUTCDate(first.getUTCDate() + 30 * index);
    return due.toISOString().slice(0, 10);
  });
}

export function documentInstallments(doc: ManualOrderDocument): InstallmentEntry[] {
  if (doc.installment_schedule?.length === doc.installments) return doc.installment_schedule;
  const base = Math.floor(doc.total_sale_price_cents / doc.installments), remainder = doc.total_sale_price_cents % doc.installments;
  return Array.from({ length: doc.installments }, (_, index) => ({ number: index + 1, amount_cents: base + (index < remainder ? 1 : 0), due_date: '' }));
}

export function installmentLines(doc: ManualOrderDocument): string[] {
  return documentInstallments(doc).map(row => {
    const money = (row.amount_cents / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' });
    return row.due_date ? `${row.number}ª ${money.replace(/\s+/g, ' ')}  - ${displayDueDate(row.due_date)}` : `${row.number}X ${money}`;
  });
}
