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
});
