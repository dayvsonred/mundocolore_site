import { Component, OnDestroy } from '@angular/core';
import { UntypedFormControl, UntypedFormGroup } from '@angular/forms';
import { Subject } from 'rxjs';
import { takeUntil } from 'rxjs/operators';
import { BRAZIL_STATES, EXTERNAL_FIELDS, ExternalContact, externalFieldValidator } from '../../core/services/external-registration.model';
import { ExternalRegistrationsService } from '../../core/services/external-registrations.service';

@Component({ selector: 'app-external-registration', templateUrl: './external-registration.component.html', styleUrls: ['./external-registration.component.scss'] })
export class ExternalRegistrationComponent implements OnDestroy {
  readonly fields = EXTERNAL_FIELDS;
  readonly states = BRAZIL_STATES;
  form = new UntypedFormGroup(Object.fromEntries(EXTERNAL_FIELDS.map(field => [field.key, new UntypedFormControl('', externalFieldValidator(field.key))])));
  website = '';
  busy = false;
  saved = false;
  error = '';
  private lastPayload = '';
  private requestId = '';
  private destroyed = new Subject<void>();
  constructor(private api: ExternalRegistrationsService) {}
  submit(): void {
    if (this.busy || this.saved) return;
    this.form.markAllAsTouched(); this.error = '';
    if (this.form.invalid) return;
    const data = Object.fromEntries(this.fields.map(field => [field.key, String(this.form.value[field.key] || '').trim()])) as ExternalContact;
    const fingerprint = JSON.stringify(data);
    if (fingerprint !== this.lastPayload) {
      this.requestId = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('');
      this.lastPayload = fingerprint;
    }
    this.busy = true; this.form.disable();
    this.api.submit(data, this.requestId, this.website).pipe(takeUntil(this.destroyed)).subscribe({
      next: () => { this.busy = false; this.saved = true; this.form.reset(); this.lastPayload = ''; this.requestId = ''; },
      error: err => { this.busy = false; this.form.enable(); this.error = err?.error?.message || 'Não foi possível enviar. Seus dados continuam no formulário; tente novamente.'; }
    });
  }
  ngOnDestroy(): void { this.destroyed.next(); this.destroyed.complete(); }
}
