import { TestBed } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { ExternalRegistrationsService } from './external-registrations.service';
import { AuthenticationService } from './auth.service';
import { ExternalRegistration } from './external-registration.model';
import { ManualRecord } from './manual-orders.service';

describe('External registration API permissions and linking contract', () => {
  let api: ExternalRegistrationsService, http: HttpTestingController;
  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [HttpClientTestingModule], providers: [{ provide: AuthenticationService, useValue: { getToken: () => 'admin-token' } }] });
    api = TestBed.inject(ExternalRegistrationsService); http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());
  it('sends the admin token and both revisions without allowing arbitrary customer values', () => {
    api.link({ id: 'submission', revision: 2 } as ExternalRegistration, { id: 'client', revision: 7 } as ManualRecord, ['phone', 'cpf']).subscribe();
    const request = http.expectOne(req => req.url.endsWith('/external-registrations/submission/link'));
    expect(request.request.headers.get('Authorization')).toBe('Bearer admin-token');
    expect(request.request.body).toEqual({ client_id: 'client', expected_revision: 2, expected_customer_revision: 7, fields: ['phone', 'cpf'] }); request.flush({});
  });
  it('keeps pagination and CPF filters on existing customer lookup', () => {
    api.customers({ name: 'Maria', cpf: '529', cursor: 'next' }).subscribe();
    const request = http.expectOne(req => req.url.endsWith('/customers-manual'));
    expect(request.request.params.get('cpf')).toBe('529'); expect(request.request.params.get('cursor')).toBe('next'); request.flush({ items: [], next_cursor: '' });
  });
});
