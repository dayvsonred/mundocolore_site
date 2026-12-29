import { Injectable } from '@angular/core';
import { HttpClient, HttpContext, HttpHeaders, HttpParams } from '@angular/common/http';
import { Observable, catchError, throwError } from 'rxjs';
import { environment } from '../../../environments/environment';
import { BACKGROUND_REQUEST } from '../http/background-request.context';
import { AuthenticationService } from './auth.service';
import { RaffleAdminEvent, RaffleCard, RaffleEvent, RaffleJoin, RafflePresence, RaffleSync, RaffleMessagePage, raffleRequestId } from '../models/raffle.model';

@Injectable({ providedIn: 'root' })
export class RaffleApiService {
  readonly base = `${environment.apiUrl}`;
  constructor(private http: HttpClient, private auth: AuthenticationService) {}
  request<T>(method: string, path: string, body?: unknown, token = '', query: Record<string, string> = {}): Observable<T> {
    let params = new HttpParams(); Object.entries(query).forEach(([key, value]) => { if (value) params = params.set(key, value); });
    return this.http.request<T>(method, `${this.base}${path}`, { body, params, context: new HttpContext().set(BACKGROUND_REQUEST, true), headers: token ? new HttpHeaders({ Authorization: `Bearer ${token}` }) : new HttpHeaders() });
  }
  publicEvent(id: string): Observable<{ event: RaffleEvent; websocketUrl: string; serverNow: number }> {
    const key = `raffle:${id}:${this.auth.getCurrentUser()?.id || 'guest'}:resume`;
    let token = ''; try { token = localStorage.getItem(key) || ''; } catch {}
    const get = (credential: string) => this.request<{ event: RaffleEvent; websocketUrl: string; serverNow: number }>('GET', `/raffles/${encodeURIComponent(id)}`, undefined, credential);
    return get(token).pipe(catchError(error => {
      if (error.status !== 401 || !token) return throwError(() => error);
      try { localStorage.removeItem(key); } catch {}
      return get('');
    }));
  }
  join(id: string, name: string, resumeCredential: string): Observable<RaffleJoin> {
    return this.request('POST', `/raffles/${encodeURIComponent(id)}/join`, { displayName: name, resumeCredential }, this.auth.isAuthenticated() ? this.auth.getToken() || '' : '');
  }
  sync(id: string, token: string, query: Record<string, string>): Observable<RaffleSync> { return this.request('GET', `/raffles/${encodeURIComponent(id)}/sync`, undefined, token, query); }
  leave(id: string, token: string, sessionId: string): Observable<unknown> { return this.request('POST', `/raffles/${encodeURIComponent(id)}/leave`, { sessionId }, token); }
  rename(id: string, token: string, name: string): Observable<{ displayName: string }> { return this.request('PATCH', `/raffles/${encodeURIComponent(id)}/me`, { displayName: name }, token); }
  admin<T>(method: string, path = '', body?: unknown, query: Record<string, string> = {}): Observable<T> { return this.request<T>(method, `/admin/raffles${path}`, body, this.auth.getToken() || '', query); }
  cards(cursor = ''): Observable<{ items: RaffleCard[]; cursor: string }> { return this.admin('GET', '', undefined, { cursor }); }
  detail(id: string): Observable<RaffleAdminEvent> { return this.admin('GET', `/${id}`); }
  create(body: unknown): Observable<RaffleAdminEvent> { return this.admin('POST', '', { ...(body as object), requestId: raffleRequestId() }); }
  save(event: RaffleAdminEvent, body: unknown): Observable<RaffleAdminEvent> { return this.admin('PATCH', `/${event.id}`, { ...(body as object), expectedVersion: event.version }); }
  addParticipant(event: RaffleAdminEvent, sourceType: string, sourceId: string, name: string, canonicalParticipantId = ''): Observable<RaffleAdminEvent> { return this.admin('POST', `/${event.id}/participants`, { sourceType, sourceId, name, canonicalParticipantId, expectedVersion: event.version }); }
  removeParticipant(event: RaffleAdminEvent, id: string): Observable<RaffleAdminEvent> { return this.admin('DELETE', `/${event.id}/participants/${id}`, { expectedVersion: event.version }); }
  action(event: RaffleAdminEvent, action: string, reason = ''): Observable<RaffleAdminEvent> { return this.admin('POST', `/${event.id}/actions`, { action, reason, expectedVersion: event.version }); }
  round(event: RaffleAdminEvent, requestId = raffleRequestId()): Observable<RaffleAdminEvent> { return this.admin('POST', `/${event.id}/rounds`, { requestId, expectedVersion: event.version }); }
  presence(id: string): Observable<RafflePresence> { return this.admin('GET', `/${id}/presence`); }
  chat(id: string): Observable<{ publicMessages: RaffleMessagePage; moderatedMessages: RaffleMessagePage }> { return this.admin('GET', `/${id}/chat`); }
}
