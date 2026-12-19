import { TestBed, fakeAsync, tick } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { AuthenticationService } from './auth.service';
import { ManualConferencesService } from './manual-conferences.service';
import { ConferenceRow, ConferenceSaveRequest } from '../../features/account/manual-conferences/manual-conference.model';

describe('ManualConferencesService', () => {
  let service: ManualConferencesService, http: HttpTestingController;
  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [HttpClientTestingModule], providers: [{ provide: AuthenticationService, useValue: { getToken: () => 'admin-token' } }] });
    service = TestBed.inject(ManualConferencesService); http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());
  it('loads every order page and every unit page, including empty import pages', () => {
    let orders: string[] = []; service.orders().subscribe(result => orders = result.map(order => order.id));
    http.expectOne(request => request.url.endsWith('/orders-manual')).flush({ items: [{ id: 'o1' }], next_cursor: 'two' });
    http.expectOne(request => request.params.get('cursor') === 'two').flush({ items: [{ id: 'o2' }], next_cursor: '' }); expect(orders).toEqual(['o1', 'o2']);
    let rows: ConferenceRow[] = [], version = 0; service.conference('order 1').subscribe(result => { rows = result.rows; version = result.revision; });
    const first = http.expectOne(request => request.url.endsWith('/orders-manual/order%201/conference'));
    expect(first.request.headers.get('Authorization')).toBe('Bearer admin-token'); first.flush({ items: [], revision: 7, next_cursor: 'next' });
    expect(rows).toEqual([]);
    http.expectOne(request => request.params.get('cursor') === 'next').flush({ items: [{ id: 'unit1', cost_price_cents: 0, sale_price_cents: 1234 }], revision: 7, next_cursor: '' });
    expect(rows.length).toBe(1); expect(rows[0].costText).toBe('0,00'); expect(rows[0].saleText).toBe('12,34'); expect(version).toBe(7);
  });
  it('retries a transient failure with the identical request id but never retries a conflict', fakeAsync(() => {
    const body: ConferenceSaveRequest = { expected_revision: 3, request_id: 'stable-request-id', reason: 'Ajuste', rows: [] };
    service.save('o1', body).subscribe(); const first = http.expectOne(request => request.method === 'PATCH');
    first.flush({}, { status: 503, statusText: 'Unavailable' }); tick(300);
    const retry = http.expectOne(request => request.method === 'PATCH'); expect(retry.request.body).toEqual(body); retry.flush({ revision: 4 });
    let status = 0; service.save('o1', body).subscribe({ error: error => status = error.status });
    http.expectOne(request => request.method === 'PATCH').flush({}, { status: 409, statusText: 'Conflict' }); tick(500);
    expect(status).toBe(409); http.expectNone(request => request.method === 'PATCH');
  }));
});
