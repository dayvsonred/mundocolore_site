import { Component, OnDestroy, OnInit } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { FormBuilder, Validators } from '@angular/forms';
import { Observable, Subscription, timer } from 'rxjs';
import { finalize } from 'rxjs/operators';
import { AuthenticationService } from '../../../core/services/auth.service';
import { RaffleApiService } from '../../../core/services/raffle-api.service';
import { RaffleWebsocketService } from '../../../core/services/raffle-websocket.service';
import { CreditColoreService } from '../../../core/services/credit-colore.service';
import { ManualOrdersService, ManualPage } from '../../../core/services/manual-orders.service';
import { RaffleAdminEvent, RaffleCard, RaffleMessage, RafflePresence, RAFFLE_STATE_LABELS } from '../../../core/models/raffle.model';

@Component({ selector: 'app-raffle-admin', templateUrl: './raffle-admin.component.html', styleUrls: ['./raffle-admin.component.scss'], providers: [RaffleWebsocketService] })
export class RaffleAdminComponent implements OnInit, OnDestroy {
  cards: RaffleCard[] = []; cursor = ''; event?: RaffleAdminEvent; presence?: RafflePresence;
  busy = false; loading = false; creating = false; error = ''; notice = ''; search = ''; sourceType = 'site'; sourceCursor = '';
  candidates: { id: string; name: string }[] = []; participantName = ''; fixed = false; predefined: string[] = [];
  linkParticipantId = '';
  moderationReason = ''; closeReason = ''; chatText = ''; chat: RaffleMessage[] = []; audit: { actor: string; action: string; at: number; reason?: string }[] = [];
  readonly labels = RAFFLE_STATE_LABELS;
  readonly form = this.fb.group({ title: ['', [Validators.required, Validators.maxLength(100)]], description: ['', Validators.maxLength(1000)], prize: ['', Validators.maxLength(200)], initialName: ['MC', Validators.maxLength(40)], winnerCount: [1, [Validators.required, Validators.min(1), Validators.max(20)]], durationSeconds: [12, [Validators.required, Validators.min(5), Validators.max(30)]], autoContinue: [false], closesAt: [this.localTime(Date.now() + 3600000), Validators.required] });
  private subscriptions = new Subscription(); private attached = ''; eventId = '';
  constructor(private fb: FormBuilder, private api: RaffleApiService, public live: RaffleWebsocketService, private route: ActivatedRoute, private router: Router, private auth: AuthenticationService, private users: CreditColoreService, private manual: ManualOrdersService) {}
  ngOnInit(): void {
    this.subscriptions.add(this.route.paramMap.subscribe(params => { this.live.stop(); this.attached = ''; this.eventId = params.get('eventId') || ''; this.event = undefined; this.creating = false; this.error = ''; this.chat = []; if (this.eventId) this.loadDetail(true); else this.loadCards(); }));
    this.subscriptions.add(timer(15000, 15000).subscribe(() => { if (this.event) { this.loadPresence(); this.loadChat(); if (!this.form.dirty && !this.busy) this.loadDetail(false); } }));
    this.subscriptions.add(this.live.notices$.subscribe(() => { if (this.event) { this.loadChat(); if (!this.form.dirty && !this.busy) this.loadDetail(false); } }));
  }
  private localTime(timestamp: number): string { const date = new Date(timestamp); return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16); }
  get positions(): number[] { return Array.from({ length: Math.min(20, Math.max(1, Number(this.form.get('winnerCount')?.value || 1))) }, (_, i) => i); }
  get editable(): boolean { return !this.event || !['DRAWING', 'COMPLETED', 'CANCELLED'].includes(this.event.state); }
  get chatStatus(): string { return { idle: 'Desconectado', connecting: 'Conectando…', connected: 'Conectado ao vivo', reconnecting: 'Reconectando…', unconfirmed: 'Sem confirmação recente', blocked: 'Acesso indisponível', closed: 'Chat encerrado', error: 'Conexão indisponível' }[this.live.state$.value]; }
  get shareUrl(): string { return this.event ? this.link(this.event.publicId) : ''; }
  link(id: string): string { return new URL(`sorteio/${encodeURIComponent(id)}`, document.baseURI).href; }
  loadCards(more = false): void { this.loading = true; this.subscriptions.add(this.api.cards(more ? this.cursor : '').pipe(finalize(() => this.loading = false)).subscribe({ next: data => { this.cards = more ? [...this.cards, ...data.items] : data.items; this.cursor = data.cursor; }, error: error => this.showError(error) })); }
  newEvent(): void { this.creating = true; this.fixed = false; this.predefined = []; this.form.reset({ title: '', description: '', prize: '', initialName: 'MC', winnerCount: 1, durationSeconds: 12, autoContinue: false, closesAt: this.localTime(Date.now() + 3600000) }); }
  open(card: RaffleCard): void { void this.router.navigate(['/minha-conta/sorteios', card.id]); }
  private hydrate(event: RaffleAdminEvent): void { this.event = event; this.form.reset({ title: event.title, description: event.description, prize: event.prize, initialName: event.initialName, winnerCount: event.winnerCount, durationSeconds: event.durationSeconds, autoContinue: event.autoContinue, closesAt: this.localTime(event.closesAt) }); this.predefined = [...(event.predefined || [])]; this.fixed = this.predefined.some(Boolean); this.attach(event); }
  loadDetail(hydrate: boolean): void {
    const id = this.eventId; this.subscriptions.add(this.api.detail(id).subscribe({ next: event => { if (id !== this.eventId) return; if (hydrate || !this.form.dirty) this.hydrate(event); this.loadPresence(); this.loadChat(); }, error: error => this.showError(error) }));
  }
  private attach(event: RaffleAdminEvent): void {
    if (this.attached === event.publicId || ['DRAFT', 'COMPLETED', 'CANCELLED'].includes(event.state)) return;
    this.attached = event.publicId; this.live.connect(event.publicId, `Admin ${(this.auth.getCurrentUser()?.name || 'Mundo Colore')}`.slice(0, 40));
  }
  save(): void {
    if (this.busy || this.form.invalid || !this.editable) { this.form.markAllAsTouched(); return; }
    const value = this.form.getRawValue(); const event = this.event;
    const predefined = this.positions.map(i => i < (event?.rounds.length || 0) ? event?.predefined[i] || '' : this.fixed ? this.predefined[i] || '' : '');
    const data = { ...value, title: value.title?.trim(), winnerCount: Number(value.winnerCount), durationSeconds: Number(value.durationSeconds), closesAt: new Date(value.closesAt || '').getTime(), predefined };
    const request = event ? this.api.save(event, data) : this.api.create(data);
    this.run(request, updated => { this.form.markAsPristine(); if (!event) void this.router.navigate(['/minha-conta/sorteios', updated.id]); else this.hydrate(updated); this.notice = 'Sorteio salvo.'; });
  }
  private run<T>(request: Observable<T>, next: (value: T) => void): void {
    if (this.busy) return; this.busy = true; this.error = ''; this.notice = '';
    this.subscriptions.add(request.pipe(finalize(() => this.busy = false)).subscribe({ next, error: error => this.showError(error) }));
  }
  private showError(error: any): void { this.error = error.error?.message || error.message || 'Não foi possível concluir. Tente novamente.'; }
  action(action: string): void { if (!this.event || this.busy) return; this.run(this.api.action(this.event, action, this.closeReason), event => { this.hydrate(event); this.loadPresence(); }); }
  start(): void { if (this.event && !this.busy) this.run(this.api.round(this.event), event => this.hydrate(event)); }
  addManual(): void { if (this.event && this.participantName.trim()) this.run(this.api.addParticipant(this.event, 'event', '', this.participantName), event => { this.hydrate(event); this.participantName = ''; }); }
  addCandidate(candidate: { id: string; name: string }): void { if (this.event) this.run(this.api.addParticipant(this.event, this.sourceType, candidate.id, candidate.name, this.linkParticipantId), event => { this.hydrate(event); this.notice = this.linkParticipantId ? 'Cadastro vinculado sem duplicar o participante.' : 'Participante adicionado.'; }); }
  remove(id: string): void { if (this.event) this.run(this.api.removeParticipant(this.event, id), event => this.hydrate(event)); }
  searchCandidates(more = false): void {
    if (this.loading) return; this.loading = true; this.error = '';
    if (this.sourceType === 'site') this.subscriptions.add(this.users.getUsers(this.search ? { name: this.search } : {}, more ? this.sourceCursor : '').pipe(finalize(() => this.loading = false)).subscribe({ next: page => { const rows = page.users.map(v => ({ id: v.id, name: v.name })); this.candidates = more ? [...this.candidates, ...rows] : rows; this.sourceCursor = page.next_cursor; }, error: error => this.showError(error) }));
    else this.subscriptions.add(this.manual.request<ManualPage>('GET', '/customers-manual', undefined, { q: this.search, limit: '20', cursor: more ? this.sourceCursor : '' }).pipe(finalize(() => this.loading = false)).subscribe({ next: page => { const rows = page.items.map(v => ({ id: v.id, name: v.name })); this.candidates = more ? [...this.candidates, ...rows] : rows; this.sourceCursor = page.next_cursor; }, error: error => this.showError(error) }));
  }
  changeSource(): void { this.candidates = []; this.sourceCursor = ''; }
  loadPresence(): void { if (!this.event) return; const id = this.event.id; this.subscriptions.add(this.api.presence(id).subscribe({ next: data => { if (this.event?.id === id) this.presence = data; }, error: error => this.showError(error) })); }
  loadChat(): void {
    if (!this.event) return; const id = this.event.id; this.subscriptions.add(this.api.chat(id).subscribe({ next: data => { if (this.event?.id === id) this.chat = [...data.publicMessages.items, ...data.moderatedMessages.items].sort((a, b) => a.createdAt - b.createdAt); }, error: error => this.showError(error) }));
  }
  moderate(visitorId: string, action: string): void { if (!this.event || !this.moderationReason.trim()) { this.error = 'Informe um motivo para a moderação.'; return; } this.run(this.api.admin('POST', `/${this.event.id}/moderation`, { visitorId, action, reason: this.moderationReason }), () => { this.notice = 'Moderação atualizada.'; this.loadPresence(); this.loadChat(); }); }
  send(): void { if (this.live.sendMessage(this.chatText)) this.chatText = ''; }
  loadAudit(): void { if (this.event) this.subscriptions.add(this.api.admin<{ items: { actor: string; action: string; at: number; reason?: string }[] }>('GET', `/${this.event.id}/audit`).subscribe({ next: data => this.audit = data.items, error: error => this.showError(error) })); }
  async copy(url = this.shareUrl): Promise<void> { try { await navigator.clipboard.writeText(url); this.notice = 'Link copiado.'; } catch { this.notice = url; } }
  whatsapp(url: string): string { return `https://wa.me/?text=${encodeURIComponent(`Venha acompanhar o sorteio Mundo Colore! ${url}`)}`; }
  ngOnDestroy(): void { this.subscriptions.unsubscribe(); this.live.stop(); }
}
