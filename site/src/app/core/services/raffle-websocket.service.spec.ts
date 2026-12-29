import { fakeAsync, tick } from '@angular/core/testing';
import { of } from 'rxjs';
import { RaffleWebsocketService } from './raffle-websocket.service';
import { RaffleApiService } from './raffle-api.service';
import { AuthenticationService } from './auth.service';
import { RaffleJoin } from '../models/raffle.model';

class FakeSocket {
  readyState = 1; onopen?: () => void; onmessage?: (event: { data: string }) => void; onclose?: () => void; onerror?: () => void;
  frames: { action: string; payload: any }[] = []; closed = false;
  send(data: string): void { this.frames.push(JSON.parse(data)); }
  close(): void { this.closed = true; this.readyState = 3; this.onclose?.(); }
  receive(value: unknown): void { this.onmessage?.({ data: JSON.stringify(value) }); }
}
describe('RaffleWebsocketService lifecycle', () => {
  let service: RaffleWebsocketService; let sockets: FakeSocket[]; let api: jasmine.SpyObj<RaffleApiService>;
  const joined: RaffleJoin = { visitorId: 'v', sessionId: 's', visitorToken: 'secret', resumeCredential: 'secret', displayName: 'AB', ticket: 'short-ticket', websocketUrl: 'wss://example.test/prod', serverNow: Date.now(), onlineUntil: Date.now() + 45000 };
  beforeEach(() => {
    sockets = []; const socketFactory = spyOn(window, 'WebSocket').and.callFake((function () { const socket = new FakeSocket(); sockets.push(socket); return socket; }) as any);
    Object.defineProperty(socketFactory, 'OPEN', { value: 1 });
    spyOn(window, 'fetch').and.returnValue(Promise.resolve({} as Response));
    api = jasmine.createSpyObj<RaffleApiService>('api', ['join', 'sync', 'rename']); Object.defineProperty(api, 'base', { value: 'https://example.test' });
    api.join.and.returnValue(of(joined)); api.sync.and.returnValue(of({ event: { id: 'public', publicId: 'public', title: 'Sorteio', state: 'OPEN', version: 1, participants: [], rounds: [] } as any, publicMessages: { items: [], cursor: '', hasMore: false }, selfMessages: { items: [], cursor: '', hasMore: false }, presence: { count: 1, asOf: joined.serverNow }, serverNow: joined.serverNow }));
    const auth = { getToken: () => null, getCurrentUser: () => null } as unknown as AuthenticationService;
    service = new RaffleWebsocketService(api, auth); spyOn(localStorage, 'getItem').and.returnValue(null); spyOn(localStorage, 'setItem');
  });
  afterEach(() => service.ngOnDestroy());
  it('does not show connected until receiving a server confirmation', fakeAsync(() => {
    service.connect('public', 'AB'); expect(api.join).toHaveBeenCalled(); expect(service.error$.value).toBe(''); expect(sockets.length).toBe(1); sockets[0]?.onopen?.(); expect(service.state$.value).toBe('connecting');
    sockets[0].receive({ type: 'presence.ack', serverNow: joined.serverNow, onlineUntil: joined.onlineUntil }); expect(service.state$.value).toBe('connected'); service.stop(); tick();
  }));
  it('closes the previous socket and cancels all timers on leaving', fakeAsync(() => {
    service.connect('public', 'AB'); const first = sockets[0]; service.connect('public', 'AB'); expect(first.closed).toBeTrue();
    const second = sockets[1]; service.stop(); const frames = second.frames.length; tick(65000); expect(second.closed).toBeTrue(); expect(second.frames.length).toBe(frames); expect(api.join.calls.count()).toBe(2);
  }));
  it('deduplicates incoming messages and recovers after moderation invalidation', fakeAsync(() => {
    service.connect('public', 'AB'); const message = { id: 'm', name: 'AB', text: 'Boa sorte', createdAt: 1 };
    sockets[0].receive({ type: 'chat.message', message }); sockets[0].receive({ type: 'chat.message', message }); expect(service.messages$.value.length).toBe(1);
    sockets[0].receive({ type: 'sync.required', reason: 'moderation' }); expect(service.messages$.value.length).toBe(0); expect(api.sync).toHaveBeenCalled(); service.stop(); tick();
  }));
});
