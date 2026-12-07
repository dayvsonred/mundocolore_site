import { Component, OnInit } from '@angular/core';
import { ManualOrdersService } from '../../../core/services/manual-orders.service';
import { finalize } from 'rxjs/operators';

@Component({
  selector: 'app-printing-admin',
  template: `<section><h1>Verificações e impressões</h1><p role="alert" *ngIf="error">{{ error }}</p><p role="status" *ngIf="message">{{ message }}</p>
    <div class="filters"><label>Tipo<select [(ngModel)]="filters['type']"><option value="">Buscas</option><option value="prints">Impressões</option><option value="events">Eventos</option></select></label>
    <label>Data (Brasília)<input type="date" [(ngModel)]="filters['day']"></label><label>Código de barras<input [(ngModel)]="filters['ean']"></label>
    <label>Cliente, pedido ou verificação<input [(ngModel)]="filters['q']"></label><label>Situação<input [(ngModel)]="filters['status']" placeholder="Ex.: ready, uncertain"></label><button (click)="load()" [disabled]="busy">Consultar</button></div>
    <div class="table"><table><thead><tr><th>Data</th><th>Código / evento</th><th>Situação</th><th>Responsável</th><th>Identificação / ações</th></tr></thead><tbody>
    <tr *ngFor="let row of rows"><td>{{ row.created_at | date:'dd/MM/yyyy HH:mm:ss' }}</td><td>{{ row.ean || row.event || row.kind }}</td><td>{{ row.status }}</td><td>{{ row.created_by }}</td><td>{{ row.verification_id || row.reference_id }}<br>
    <button *ngIf="row.entity_type === 'verification' && row.status === 'ready'" (click)="revoke(row.id)" [disabled]="busy">Revogar QR público</button>
    <ng-container *ngIf="row.entity_type === 'print_attempt' && (row.status === 'uncertain' || row.status === 'prepared')"><button (click)="resolve(row, false)" [disabled]="busy">Confirmar que não foi impresso / liberar</button><button (click)="resolve(row, true)" [disabled]="busy">Confirmar envio após conferência</button></ng-container></td></tr></tbody></table></div>
    <button *ngIf="next" (click)="load(true)" [disabled]="busy">Carregar mais</button></section>`,
  styles: [`section{font-size:16px}.filters{display:flex;gap:12px;flex-wrap:wrap;margin:20px 0}label{display:flex;flex-direction:column;gap:6px}input,select,button{font:inherit;min-height:40px;padding:6px;border:1px solid #aaa;border-radius:5px}button{cursor:pointer;margin:4px}.table{overflow:auto}table{width:100%;border-collapse:collapse}th,td{text-align:left;vertical-align:top;padding:12px;border-bottom:1px solid #ddd;overflow-wrap:anywhere}`]
})
export class PrintingAdminComponent implements OnInit {
  rows: any[] = []; next = ''; error = ''; message = ''; busy = false;
  filters: Record<string, string> = { type: '', day: '', ean: '', status: '', q: '' };
  constructor(private api: ManualOrdersService) {}
  ngOnInit(): void { this.load(); }
  load(more = false): void {
    this.busy = true; this.error = '';
    this.api.request<any>('GET', '/printing/verifications', undefined, { ...this.filters, cursor: more ? this.next : '' })
      .pipe(finalize(() => this.busy = false)).subscribe({ next: r => { this.rows = more ? [...this.rows, ...r.items] : r.items; this.next = r.next_cursor; }, error: e => this.error = e.error?.message || 'Falha ao consultar registros.' });
  }
  revoke(id: string): void {
    if (!confirm('Revogar o acesso público a este pedido por este QR Code?')) return;
    this.action(`/printing/verifications/${id}/revoke`, 'POST', {});
  }
  resolve(row: any, sent: boolean): void {
    const reason = prompt('Após conferir o spooler e a etiqueta física, informe o motivo desta resolução:');
    if (!reason?.trim()) return;
    this.action(`/printing/prints/${row.id}`, 'PATCH', { status: sent ? (row.transport === 'usb' ? 'sent_device' : row.transport === 'mock' ? 'simulated' : 'sent_spooler') : 'failed', printed_at: row.printed_at || row.created_at, resolution_reason: reason.trim() });
  }
  private action(path: string, method: string, body: unknown): void {
    this.busy = true; this.api.request(method, path, body).pipe(finalize(() => this.busy = false)).subscribe({ next: () => { this.message = 'Operação registrada.'; this.load(); }, error: e => this.error = e.error?.message || 'Falha na operação.' });
  }
}
