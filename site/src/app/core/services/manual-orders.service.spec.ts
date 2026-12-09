import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { ManualOrdersService } from './manual-orders.service';
import { AuthenticationService } from './auth.service';
import { environment } from '../../../environments/environment';

describe('ManualOrdersService', () => {
  it('sends the existing Bearer token and pagination filters', () => {
    TestBed.configureTestingModule({ imports: [HttpClientTestingModule], providers: [
      { provide: AuthenticationService, useValue: { getToken: () => 'admin-token' } }
    ] });
    const service = TestBed.inject(ManualOrdersService);
    const http = TestBed.inject(HttpTestingController);
    service.request('GET', '/orders-manual', undefined, { collection_key: 'TEST#2026#summer', cursor: 'page2' }).subscribe();
    const req = http.expectOne(r => r.url === `${environment.apiUrl}/orders-manual`);
    expect(req.request.headers.get('Authorization')).toBe('Bearer admin-token');
    expect(req.request.params.get('collection_key')).toBe('TEST#2026#summer');
    expect(req.request.params.get('cursor')).toBe('page2');
    req.flush({ items: [], next_cursor: '' }); http.verify();
  });
  it('loads every filtered page for bulk selection even when a page has no matches', () => {
    TestBed.configureTestingModule({ imports: [HttpClientTestingModule], providers: [
      { provide: AuthenticationService, useValue: { getToken: () => 'admin-token' } }
    ] });
    const service = TestBed.inject(ManualOrdersService), http = TestBed.inject(HttpTestingController);
    let result: any[] = [];
    service.allClientItems('c1', { checked: 'true' }).subscribe(items => result = items);
    const first = http.expectOne(r => !r.params.has('cursor'));
    expect(first.request.params.get('checked')).toBe('true');
    first.flush({ items: [{ id: '1' }], next_cursor: 'two' });
    http.expectOne(r => r.params.get('cursor') === 'two').flush({ items: [], next_cursor: 'three' });
    http.expectOne(r => r.params.get('cursor') === 'three').flush({ items: [{ id: '2' }], next_cursor: '' });
    expect(result.map(item => item.id)).toEqual(['1', '2']); http.verify();
  });
});
