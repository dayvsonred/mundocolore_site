import { CompleteManualOrder } from '../../../core/services/manual-order-complete.service';
import { spreadsheetRow } from '../../../shared/components/web-spreadsheet/web-spreadsheet.model';
import { manualPaymentWebSpreadsheet } from '../manual-admin/manual-payment-web-spreadsheet';

export interface BillingRow {
  key: string;
  clientId: string;
  client: string;
  itemId: string;
  code: string;
  color: string;
  size: string;
  number: number;
  dueDate: string;
  amountCents: number;
  cells: (string | number)[];
}
export interface BillingSource { length: number; rowAt(index: number): BillingRow; }

/** Keep item×installment expansion lazy, including orders with 360 installments. */
export function billingSource(order: CompleteManualOrder): BillingSource {
  const sheet = manualPaymentWebSpreadsheet(order.documents, 'all');
  const blocks: { start: number; end: number; doc: CompleteManualOrder['documents'][number]; item: CompleteManualOrder['items'][number] }[] = [];
  let length = 0;
  order.documents.forEach(doc => doc.items.forEach(item => {
    blocks.push({ start: length, end: length + doc.installments, doc, item }); length += doc.installments;
  }));
  return { length, rowAt(index) {
    if (!Number.isInteger(index) || index < 0 || index >= length) throw new Error('Linha de cobrança inválida.');
    let left = 0, right = blocks.length - 1;
    while (left < right) { const middle = Math.floor((left + right) / 2); if (blocks[middle].end <= index) left = middle + 1; else right = middle; }
    const { start, doc, item } = blocks[left], number = index - start + 1;
    const cells = spreadsheetRow(sheet, index);
    return { key: JSON.stringify([doc.order_id, doc.client_id, item.id, number]), clientId: doc.client_id,
      client: doc.customer_name, itemId: item.id, code: item.code || '', color: item.color || '', size: item.size || '',
      number, dueDate: String(cells[5]), amountCents: Number(cells[8]), cells };
  } };
}

export const BILLING_TEMPLATE = `🌸 Oieeee, {{cliente}}!

{{lembrete}} 💕

{{resumo}}

━━━━━━━━━━━━━━━
✨ PIX / CNPJ ✨
👉 {{pix}}
━━━━━━━━━━━━━━━

Assim que efetuar o pagamento, me envia o comprovante para que eu possa dar baixa 🥰

Obrigada sempre pelo carinho e preferência 💖`;

const money = (cents: number) => (cents / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' }).replace(/\u00a0/g, ' ');

function saoPauloToday(now: Date): string {
  const parts = new Intl.DateTimeFormat('en', { timeZone: 'America/Sao_Paulo', year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(now);
  const part = (type: string) => parts.find(value => value.type === type)!.value;
  return `${part('year')}-${part('month')}-${part('day')}`;
}

function dueDateText(date: string, today: string): string {
  if (!date) return 'Sem vencimento definido';
  // Compare calendar days, independently of local time and daylight saving.
  const days = Math.round((Date.parse(`${date}T00:00:00Z`) - Date.parse(`${today}T00:00:00Z`)) / 86400000);
  const relative = days === 0 ? 'Hoje' : days === 1 ? 'Amanhã' : days > 1 ? `Em ${days} dias` :
    days < 0 ? `Vencido há ${-days} ${days === -1 ? 'dia' : 'dias'}` : '';
  return [date.split('-').reverse().join('/'), relative].filter(Boolean).join(' ');
}

function customerDisplayName(name: string): string {
  if (name !== name.toLocaleUpperCase('pt-BR')) return name;
  const particles = new Set(['de', 'da', 'das', 'do', 'dos', 'e']);
  return name.toLocaleLowerCase('pt-BR').replace(/\p{L}[\p{L}\p{M}]*/gu, (word, offset: number) =>
    offset > 0 && particles.has(word) ? word : word.charAt(0).toLocaleUpperCase('pt-BR') + word.slice(1));
}

export function billingTotal(rows: BillingRow[]): number {
  const total = rows.reduce((sum, row) => sum + row.amountCents, 0);
  if (!Number.isSafeInteger(total)) throw new Error('O total selecionado excede a precisão suportada.');
  return total;
}

/** Customer identity, installment number and due date define a group. Repeated units remain separate. */
export function billingSummary(rows: BillingRow[], includeItems = true, now = new Date()): string {
  if (!rows.length) return '';
  const clients = new Map<string, BillingRow[]>();
  rows.forEach(row => {
    if (!clients.has(row.clientId)) clients.set(row.clientId, []);
    clients.get(row.clientId)!.push(row);
  });
  const today = saoPauloToday(now), summaries: string[] = [];
  clients.forEach(clientRows => {
    const groups = new Map<string, BillingRow[]>();
    clientRows.forEach(row => {
      const key = JSON.stringify([row.number, row.dueDate]);
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key)!.push(row);
    });
    const installments = [...groups.values()].sort((a, b) => a[0].number - b[0].number ||
      (a[0].dueDate || '9999-12-31').localeCompare(b[0].dueDate || '9999-12-31'));
    const blocks = [`🛍️ Resumo da compra — ${customerDisplayName(clientRows[clientRows.length - 1].client)}`];
    let previousDue: string | undefined;
    installments.forEach(items => {
      const row = items[0], lines: string[] = [];
      if (row.dueDate !== previousDue) lines.push(`📅 Vencimento: ${dueDateText(row.dueDate, today)}`);
      previousDue = row.dueDate;
      lines.push(`💳 ${row.number}ª parcela`);
      if (includeItems) lines.push('', 'Itens da compra', ...items.map(item =>
        `• ${[item.code, item.color, item.size].filter(Boolean).join(' / ')} — ${money(item.amountCents)}`));
      blocks.push(lines.join('\n'));
    });
    blocks.push(`━━━━━━━━━━━━━━\n💰 Total a pagar: ${money(billingTotal(clientRows))}`);
    summaries.push(blocks.join('\n\n'));
  });
  if (clients.size > 1) summaries.push(`━━━━━━━━━━━━━━\n💰 Total geral: ${money(billingTotal(rows))}`);
  return summaries.join('\n\n');
}

export function billingMessage(rows: BillingRow[], pix: string, template = BILLING_TEMPLATE, now = new Date(), includeItems = true): string {
  if (!rows.length) return '';
  const today = saoPauloToday(now);
  const sameNumber = rows.every(row => row.number === rows[0].number), dueToday = rows.every(row => row.dueDate === today);
  const reminder = dueToday ? sameNumber ? `Passando para lembrar que hoje vence a ${rows[0].number}ª prestação da sua compra` :
    'Passando para lembrar das parcelas da sua compra que vencem hoje' : 'Passando para lembrar das parcelas selecionadas da sua compra';
  const summary = billingSummary(rows, includeItems, now);
  const values: Record<string, string> = {
    cliente: rows[rows.length - 1].client, lembrete: reminder, total: money(billingTotal(rows)), pix: pix.trim() || '[Informe a chave PIX ou CNPJ]',
    resumo: summary, itens: summary
  };
  return template.replace(/\{\{(cliente|lembrete|total|pix|itens|resumo)\}\}/g, (_match, key: string) => values[key]);
}
