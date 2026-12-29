import { Component, OnDestroy, OnInit } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { Subscription, timer } from 'rxjs';
import { RaffleApiService } from '../../../core/services/raffle-api.service';
import { RaffleWebsocketService } from '../../../core/services/raffle-websocket.service';
import { RaffleConnectionState, RaffleEvent, RaffleRound, RAFFLE_STATE_LABELS } from '../../../core/models/raffle.model';

@Component({ selector: 'app-raffle-page', templateUrl: './raffle-page.component.html', styleUrls: ['./raffle-page.component.scss'], providers: [RaffleWebsocketService] })
export class RafflePageComponent implements OnInit, OnDestroy {
  event?: RaffleEvent; publicId = ''; name = ''; text = ''; error = ''; shareNotice = ''; entered = false; loading = true;
  phase = 'waiting'; animatedName = 'Sua sorte tem lugar aqui'; seconds = 0; celebrating = false;
  readonly stateLabels = RAFFLE_STATE_LABELS;
  readonly connectionLabels: Record<RaffleConnectionState, string> = { idle: 'Ainda não conectado', connecting: 'Conectando…', connected: 'Conectado ao vivo', reconnecting: 'Reconectando…', unconfirmed: 'Sem confirmação recente', blocked: 'Acesso indisponível', closed: 'Evento encerrado', error: 'Entre novamente' };
  readonly particles = Array.from({ length: 48 }, (_, i) => ({ x: (i * 37) % 100, delay: (i % 8) * 90, color: ['#fedb59', '#bba4ff', '#81e3cd', '#ff9fbd'][i % 4] }));
  private subscriptions = new Subscription(); private effect?: ReturnType<typeof setTimeout>; private celebrated = new Set<string>(); private tick = 0;
  private verifyAfter = 0;
  constructor(private route: ActivatedRoute, private api: RaffleApiService, public live: RaffleWebsocketService) {}
  ngOnInit(): void {
    this.subscriptions.add(this.route.paramMap.subscribe(params => { this.live.stop(); this.publicId = params.get('publicId') || ''; this.entered = false; this.event = undefined; this.loading = true; this.error = ''; this.load(); }));
    this.subscriptions.add(this.live.event$.subscribe(event => { if (event) { this.event = event; this.updateAnimation(); } }));
    this.subscriptions.add(timer(0, 90).subscribe(() => this.updateAnimation()));
  }
  private load(): void { this.subscriptions.add(this.api.publicEvent(this.publicId).subscribe({ next: data => { this.event = data.event; this.name = data.event.initialName || 'MC'; this.loading = false; this.updateAnimation(); }, error: error => { this.error = error.error?.message || 'Sorteio indisponível. Confira o link com a loja.'; this.loading = false; } })); }
  enter(): void { if (!this.name.trim() || this.name.length > 40) return; this.entered = true; this.live.connect(this.publicId, this.name); }
  randomName(): void { const names = ['Estrela', 'Arco-íris', 'Girassol', 'Alegria', 'Borboleta', 'Brisa']; this.name = `${names[Math.floor(Math.random() * names.length)]} ${Math.floor(Math.random() * 90 + 10)}`; }
  rename(): void { this.live.rename(this.name); }
  send(): void { if (this.live.sendMessage(this.text)) this.text = ''; }
  get closed(): boolean { return !!this.event && ['COMPLETED', 'CANCELLED'].includes(this.event.state); }
  get winners(): RaffleRound[] { return this.event?.rounds.filter(r => r.finalized && !!r.winnerName) || []; }
  get round(): RaffleRound | undefined {
    const rounds = this.event?.rounds || []; const latest = rounds[rounds.length - 1];
    if (latest && !latest.finalized && this.live.now() < latest.startAt && rounds.length > 1) return rounds[rounds.length - 2];
    return latest;
  }
  private updateAnimation(): void {
    if (!this.event) return;
    const round = this.round; const now = this.live.now();
    for (const winner of this.winners) {
      if (!this.celebrated.has(winner.id)) { this.celebrated.add(winner.id); if (now - winner.revealAt < 20000 && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) { this.celebrating = true; if (this.effect) clearTimeout(this.effect); this.effect = setTimeout(() => this.celebrating = false, 5000); } }
    }
    if (this.event.state === 'CANCELLED') { this.phase = 'closed'; this.animatedName = 'Obrigado por estar aqui'; return; }
    if (!round) { this.phase = 'waiting'; this.animatedName = this.event.state === 'PAUSED' ? 'Uma pequena pausa' : 'Sua sorte tem lugar aqui'; return; }
    if (round.finalized && round.winnerName) { this.phase = 'winner'; this.animatedName = round.winnerName; return; }
    if (now < round.startAt) { this.phase = 'countdown'; this.seconds = Math.ceil((round.startAt - now) / 1000); this.animatedName = 'Prepare a torcida!'; return; }
    if (now >= round.revealAt) {
      this.phase = 'confirming'; this.animatedName = 'Confirmando o resultado…';
      // A missed push must not leave a healthy connection waiting forever.
      if (now >= this.verifyAfter) {
        this.verifyAfter = now + 5000;
        if (this.entered && this.live.state$.value !== 'closed') this.live.refresh();
        else { const publicId = this.publicId; this.subscriptions.add(this.api.publicEvent(publicId).subscribe({ next: data => { if (publicId === this.publicId) this.event = data.event; }, error: () => undefined })); }
      }
      return;
    }
    this.phase = 'drawing'; const people = this.event.participants.filter(p => !p.wonRound);
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) { this.animatedName = 'Sorteando os participantes…'; return; }
    const progress = (now - round.startAt) / (round.revealAt - round.startAt); const cadence = progress > .75 ? 4 : 1;
    if (++this.tick % cadence === 0 && people.length) this.animatedName = people[Math.floor(Math.random() * people.length)].name;
  }
  async share(): Promise<void> {
    try { if (navigator.share) await navigator.share({ title: this.event?.title || 'Sorteio Mundo Colore', url: location.href }); else { await navigator.clipboard.writeText(location.href); this.shareNotice = 'Link copiado!'; } }
    catch { this.shareNotice = location.href; }
  }
  trackMessage(_: number, message: { id: string }): string { return message.id; }
  ngOnDestroy(): void { this.subscriptions.unsubscribe(); this.live.stop(); if (this.effect) clearTimeout(this.effect); }
}
