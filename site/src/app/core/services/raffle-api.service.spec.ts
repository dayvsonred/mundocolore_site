import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { AuthenticationService } from './auth.service';
import { RaffleApiService } from './raffle-api.service';
import { BACKGROUND_REQUEST } from '../http/background-request.context';

describe('RaffleApiService credentials', () => {
  let api: RaffleApiService; let http: HttpTestingController;
  const auth = { getToken: () => 'site-jwt', isAuthenticated: () => false, getCurrentUser: () => null };
  beforeEach(() => { TestBed.configureTestingModule({ imports: [HttpClientTestingModule], providers: [RaffleApiService, { provide: AuthenticationService, useValue: auth }] }); api = TestBed.inject(RaffleApiService); http = TestBed.inject(HttpTestingController); });
  afterEach(() => http.verify());
  it('allows anonymous join without attaching site credentials', () => {
    api.join('public-id', 'AB', '').subscribe(); const request = http.expectOne(`${api.base}/raffles/public-id/join`);
    expect(request.request.headers.has('Authorization')).toBeFalse(); expect(request.request.body.displayName).toBe('AB'); expect(request.request.context.get(BACKGROUND_REQUEST)).toBeTrue(); request.flush({});
  });
  it('uses only the event credential for public recovery', () => {
    api.sync('public-id', 'visitor-secret', { publicCursor: 'cursor' }).subscribe(); const request = http.expectOne(`${api.base}/raffles/public-id/sync?publicCursor=cursor`);
    expect(request.request.headers.get('Authorization')).toBe('Bearer visitor-secret'); request.flush({});
  });
  it('protects the admin calls with the site JWT', () => {
    api.cards().subscribe(); const request = http.expectOne(`${api.base}/admin/raffles`);
    expect(request.request.headers.get('Authorization')).toBe('Bearer site-jwt'); request.flush({ items: [], cursor: '' });
  });
  it('keeps a known blocked identity on public metadata instead of bypassing a ban', () => {
    spyOn(localStorage, 'getItem').and.returnValue('visitor-secret');
    let status = 0; api.publicEvent('public-id').subscribe({ error: error => status = error.status });
    const request = http.expectOne(`${api.base}/raffles/public-id`); expect(request.request.headers.get('Authorization')).toBe('Bearer visitor-secret');
    request.flush({ message: 'Blocked' }, { status: 403, statusText: 'Forbidden' }); expect(status).toBe(403);
  });
});
