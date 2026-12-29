import { Injectable, OnDestroy } from '@angular/core';
import { BehaviorSubject, Subject, Subscription, timer } from 'rxjs';
import { RaffleApiService } from './raffle-api.service';
import { AuthenticationService } from './auth.service';
import { RaffleConnectionState, RaffleEvent, RaffleJoin, RaffleMessage, raffleRequestId } from '../models/raffle.model';

/** Provided by each page: no application-wide socket or timer survives navigation. */
@Injectable()
export class RaffleWebsocketService implements OnDestroy {
  readonly state$ = new BehaviorSubject<RaffleConnectionState>('idle');
  readonly event$ = new BehaviorSubject<RaffleEvent | null>(null);
  readonly messages$ = new BehaviorSubject<RaffleMessage[]>([]);
  readonly count$ = new BehaviorSubject(0);
  readonly error$ = new BehaviorSubject('');
  readonly notices$ = new Subject<void>();
  visitorId = ''; name = ''; lastConfirmed = 0;
  private publicId = ''; private token = ''; private sessionId = ''; private active = false;
  private socket?: WebSocket; private life = new Subscription(); private beat?: Subscription;
  private retryHandle?: ReturnType<typeof setTimeout>; private retries = 0; private seq = 0;
  private run = 0; private offset = 0; private onlineUntil = 0; private syncing = false; private again = false;
  private publicCursor = ''; private selfCursor = ''; private authSnapshot = '';
  private onlineListener = () => { if (this.active && this.socket?.readyState !== WebSocket.OPEN) this.reconnect(true); };
  private visibilityListener = () => { if (this.active) { this.presence(); if (document.visibilityState === 'visible') this.refresh(); } };
  private storageListener = (e: StorageEvent) => { if (e.key === 'currentUser' || e.key === 'token' || e.key === 'access_token') this.checkAuth(); };
  private restoreAfterPageShow = false;
  private pagehideListener = () => { this.restoreAfterPageShow = this.active; this.leaveBestEffort(); this.finish('idle'); };
  private pageshowListener = (event: PageTransitionEvent) => { if (event.persisted && this.restoreAfterPageShow) { this.restoreAfterPageShow = false; this.connect(this.publicId, this.name); } };
  constructor(private api: RaffleApiService, private auth: AuthenticationService) {}
  now(): number { return Date.now() + this.offset; }
  private credentialKey(): string { return `raffle:${this.publicId}:${this.auth.getCurrentUser()?.id || 'guest'}:resume`; }
  private readResume(): string { try { return localStorage.getItem(this.credentialKey()) || ''; } catch { return this.token; } }
  connect(publicId: string, name: string): void {
    this.stop(); this.run++; this.life = new Subscription(); this.active = true;
    this.publicId = publicId; this.name = name.trim(); this.retries = 0; this.authSnapshot = this.auth.getToken() || '';
    this.messages$.next([]); this.publicCursor = ''; this.selfCursor = ''; this.error$.next('');
    this.event$.next(null); this.count$.next(0); this.onlineUntil = 0;
    window.addEventListener('online', this.onlineListener); document.addEventListener('visibilitychange', this.visibilityListener);
    window.addEventListener('storage', this.storageListener); window.addEventListener('pagehide', this.pagehideListener);
    window.addEventListener('pageshow', this.pageshowListener);
    this.open();
  }
  private open(): void {
    if (!this.active) return;
    this.state$.next(this.retries ? 'reconnecting' : 'connecting'); const run = this.run;
    this.life.add(this.api.join(this.publicId, this.name, this.readResume()).subscribe({
      next: joined => { if (this.active && run === this.run) this.attach(joined); },
      error: error => {
        if (!this.active || run !== this.run) return;
        if ([400, 401, 403, 404, 410].includes(error.status)) {
          if (error.status === 401) { try { localStorage.removeItem(this.credentialKey()); } catch {} }
          this.fail(error.error?.message || 'Não foi possível entrar.', error.status === 403 ? 'blocked' : 'error');
        } else this.reconnect();
      }
    }));
  }
  private attach(joined: RaffleJoin): void {
    this.token = joined.visitorToken; this.visitorId = joined.visitorId; this.sessionId = joined.sessionId; this.seq = 0;
    this.offset = joined.serverNow - Date.now(); this.name = joined.displayName;
    try { localStorage.setItem(this.credentialKey(), joined.resumeCredential); } catch {}
    let url: URL;
    try { url = new URL(joined.websocketUrl); if (url.protocol !== 'wss:') throw new Error(); url.searchParams.set('ticket', joined.ticket); }
    catch { this.fail('O endereço WebSocket não está configurado.', 'error'); return; }
    const socket = new WebSocket(url.toString()); this.socket = socket;
    socket.onopen = () => { if (socket !== this.socket) return; this.send('hello', {}); };
    socket.onmessage = event => {
      if (socket !== this.socket || !this.active) return;
      try { this.receive(JSON.parse(event.data)); } catch { this.error$.next('Não foi possível ler uma atualização.'); this.refresh(); }
    };
    socket.onclose = () => { if (socket === this.socket && this.active) this.reconnect(); };
    socket.onerror = () => { if (socket === this.socket) socket.close(); };
    this.beat?.unsubscribe();
    this.beat = timer(1000, 1000).subscribe(tick => {
      this.checkAuth();
      if (!this.active) return;
      if (tick % 15 === 0) this.presence();
      if (this.onlineUntil && this.now() > this.onlineUntil) { this.state$.next('unconfirmed'); if (this.now() > this.onlineUntil + 10000) this.reconnect(); }
    });
  }
  private receive(message: any): void {
    switch (message.type) {
      case 'presence.ack':
        this.offset = Number(message.serverNow) - Date.now(); this.onlineUntil = Number(message.onlineUntil);
        this.lastConfirmed = Number(message.serverNow); this.state$.next('connected'); this.retries = 0;
        if (message.presence) this.count$.next(Number(message.presence.count) || 0);
        break;
      case 'sync.required':
        if (message.reason === 'moderation') { this.messages$.next([]); this.publicCursor = ''; this.selfCursor = ''; }
        this.refresh(); this.notices$.next(); break;
      case 'chat.message': this.merge([message.message]); this.notices$.next(); break;
      case 'chat.ack': break;
      case 'error':
        this.error$.next(message.message || 'Não foi possível concluir a operação.');
        if (message.status === 401) { try { localStorage.removeItem(this.credentialKey()); } catch {} }
        if (message.status === 410) this.life.add(this.api.publicEvent(this.publicId).subscribe({ next: data => this.event$.next(data.event), error: () => undefined }));
        if ([401, 403, 410].includes(message.status)) this.fail(message.message, message.status === 403 ? 'blocked' : message.status === 410 ? 'closed' : 'error');
        else if (message.status === 409 && message.message === 'REJOIN_REQUIRED') this.reconnect();
        break;
    }
  }
  refresh(): void {
    if (!this.active || !this.token) return;
    if (this.syncing) { this.again = true; return; }
    this.syncing = true; const run = this.run;
    this.life.add(this.api.sync(this.publicId, this.token, { publicCursor: this.publicCursor, selfCursor: this.selfCursor }).subscribe({
      next: data => {
        if (run !== this.run || !this.active) return; this.syncing = false; this.offset = data.serverNow - Date.now();
        if (!this.event$.value || data.event.version >= this.event$.value.version) this.event$.next(data.event);
        this.count$.next(data.presence.count); this.publicCursor = data.publicMessages.cursor; this.selfCursor = data.selfMessages.cursor;
        this.merge([...data.publicMessages.items, ...data.selfMessages.items]);
        const again = this.again || data.publicMessages.hasMore || data.selfMessages.hasMore; this.again = false;
        if (['COMPLETED', 'CANCELLED'].includes(data.event.state)) { this.finish('closed'); return; }
        if (again) this.refresh();
      },
      error: error => { if (run !== this.run) return; this.syncing = false; if ([401, 403].includes(error.status)) this.fail(error.error?.message || 'Entrada indisponível.', error.status === 403 ? 'blocked' : 'error'); else this.error$.next('Falha ao atualizar. A conexão tentará recuperar o evento.'); }
    }));
  }
  private merge(incoming: RaffleMessage[]): void {
    const byId = new Map(this.messages$.value.map(m => [m.id, m])); incoming.forEach(m => byId.set(m.id, m));
    this.messages$.next(Array.from(byId.values()).sort((a, b) => a.createdAt - b.createdAt).slice(-100));
  }
  sendMessage(text: string): boolean {
    if (!text.trim() || text.length > 500 || this.state$.value !== 'connected') return false;
    const messageId = raffleRequestId();
    const sent = this.send('chat.send', { messageId, text: text.trim() });
    // The canonical message is received from the server, including retained own messages.
    return sent;
  }
  rename(name: string): void {
    if (!this.token || !name.trim()) return;
    this.life.add(this.api.rename(this.publicId, this.token, name.trim()).subscribe({ next: result => this.name = result.displayName, error: error => this.error$.next(error.error?.message || 'Não foi possível alterar o nome.') }));
  }
  private presence(): void { this.send('presence', { seq: ++this.seq, visibilityState: document.visibilityState }); }
  private send(action: string, payload: unknown): boolean {
    if (this.socket?.readyState !== WebSocket.OPEN) return false;
    try { this.socket.send(JSON.stringify({ action, payload })); return true; }
    catch { this.reconnect(); return false; }
  }
  private reconnect(immediate = false): void {
    if (!this.active || this.retryHandle) return;
    this.beat?.unsubscribe(); const socket = this.socket; this.socket = undefined; socket?.close();
    this.state$.next('reconnecting'); const delay = immediate ? 0 : Math.min(30000, 1000 * 2 ** Math.min(this.retries++, 5)) + Math.random() * 1000;
    this.retryHandle = setTimeout(() => { this.retryHandle = undefined; this.open(); }, delay);
  }
  private checkAuth(): void { if (this.active && (this.auth.getToken() || '') !== this.authSnapshot) this.fail('A sessão do site mudou. Entre no evento novamente.', 'error'); }
  private fail(message: string, state: RaffleConnectionState): void { this.error$.next(message); this.finish(state); }
  private finish(state: RaffleConnectionState): void {
    this.active = false; this.beat?.unsubscribe(); if (this.retryHandle) clearTimeout(this.retryHandle); this.retryHandle = undefined;
    const socket = this.socket; this.socket = undefined; socket?.close(); this.state$.next(state);
  }
  private leaveBestEffort(): void {
    if (this.active && this.token && this.sessionId) {
      void fetch(`${this.api.base}/raffles/${encodeURIComponent(this.publicId)}/leave`, { method: 'POST', headers: { Authorization: `Bearer ${this.token}`, 'Content-Type': 'application/json' }, body: JSON.stringify({ sessionId: this.sessionId }), keepalive: true }).catch(() => undefined);
    }
  }
  stop(): void {
    this.leaveBestEffort();
    this.finish('idle'); this.run++; this.life.unsubscribe(); this.syncing = false; this.again = false;
    window.removeEventListener('online', this.onlineListener); document.removeEventListener('visibilitychange', this.visibilityListener);
    window.removeEventListener('storage', this.storageListener); window.removeEventListener('pagehide', this.pagehideListener);
    window.removeEventListener('pageshow', this.pageshowListener);
  }
  ngOnDestroy(): void { this.stop(); this.state$.complete(); this.event$.complete(); this.messages$.complete(); this.count$.complete(); this.error$.complete(); this.notices$.complete(); }
}
