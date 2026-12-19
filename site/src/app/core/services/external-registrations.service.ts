import { Injectable } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { Observable } from 'rxjs';
import { environment } from '../../../environments/environment';
import { ManualOrdersService, ManualPage, ManualRecord } from './manual-orders.service';
import { ExternalContact, ExternalField, ExternalRegistration, ExternalRegistrationPage } from './external-registration.model';

@Injectable({ providedIn: 'root' })
export class ExternalRegistrationsService {
  constructor(private http: HttpClient, private admin: ManualOrdersService) {}
  submit(data: ExternalContact, requestId: string, website: string): Observable<{ id: string; message: string }> {
    return this.http.post<{ id: string; message: string }>(`${environment.apiUrl}/public-customer-registrations`, { ...data, request_id: requestId, website });
  }
  list(filters: Record<string, string>): Observable<ExternalRegistrationPage> {
    return this.admin.request('GET', '/external-registrations', undefined, filters);
  }
  detail(id: string): Observable<ExternalRegistration> {
    return this.admin.request('GET', `/external-registrations/${encodeURIComponent(id)}`);
  }
  customers(filters: Record<string, string>): Observable<ManualPage> {
    return this.admin.request('GET', '/customers-manual', undefined, filters);
  }
  customer(id: string): Observable<ManualRecord> {
    return this.admin.request('GET', `/customers-manual/${encodeURIComponent(id)}`);
  }
  link(submission: ExternalRegistration, customer: ManualRecord, fields: ExternalField[]): Observable<ExternalRegistration> {
    return this.admin.request('POST', `/external-registrations/${encodeURIComponent(submission.id)}/link`, {
      client_id: customer.id, expected_revision: submission.revision, expected_customer_revision: customer.revision || 0, fields
    });
  }
}
