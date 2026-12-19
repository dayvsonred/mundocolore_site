import { TestBed, ComponentFixture } from '@angular/core/testing';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { RouterTestingModule } from '@angular/router/testing';
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import { ExternalRegistrationModule } from './external-registration.module';
import { ExternalRegistrationComponent } from './external-registration.component';
import { AuthenticationService } from '../../core/services/auth.service';
import { EXTERNAL_FIELDS, externalFieldValidator, validExternalCPF } from '../../core/services/external-registration.model';
import { FormControl } from '@angular/forms';

describe('Public customer registration', () => {
  let fixture: ComponentFixture<ExternalRegistrationComponent>, component: ExternalRegistrationComponent, http: HttpTestingController;
  beforeEach(async () => {
    await TestBed.configureTestingModule({ imports: [ExternalRegistrationModule, HttpClientTestingModule, RouterTestingModule, NoopAnimationsModule],
      providers: [{ provide: AuthenticationService, useValue: { getToken: () => '' } }] }).compileComponents();
    fixture = TestBed.createComponent(ExternalRegistrationComponent); component = fixture.componentInstance; http = TestBed.inject(HttpTestingController); fixture.detectChanges();
  });
  afterEach(() => { http.verify(); fixture.destroy(); });
  function validForm(): void { component.form.patchValue({ name: 'Maria Silva', phone: '31999999999', cpf: '52998224725', postal_code: '30110000', state: 'MG' }); }
  it('renders the twelve fields without requiring authentication and prevents invalid submissions', () => {
    expect(component.fields.length).toBe(12); expect(fixture.nativeElement.querySelectorAll('.fields label').length).toBe(12);
    component.submit(); fixture.detectChanges(); expect(component.form.invalid).toBeTrue(); expect(fixture.nativeElement.textContent).toContain('Preencha este campo.');
    http.expectNone(request => request.url.includes('public-customer-registrations'));
  });
  it('uses masked input and sends only the form fields without a login token', () => {
    const phone = fixture.nativeElement.querySelector('input[autocomplete="tel"]') as HTMLInputElement;
    phone.value = '31999999999'; phone.dispatchEvent(new Event('input')); fixture.detectChanges();
    expect(phone.value).toBe('(31) 99999-9999'); expect(component.form.value.phone).toBe('31999999999');
    component.form.patchValue({ name: 'Maria' }); component.submit();
    const request = http.expectOne(req => req.url.endsWith('/public-customer-registrations'));
    expect(request.request.headers.has('Authorization')).toBeFalse(); expect(request.request.method).toBe('POST');
    expect(request.request.body.request_id).toMatch(/^[a-f0-9]{32}$/); expect(request.request.body.name).toBe('Maria');
    expect(Object.keys(request.request.body).sort()).toEqual([...EXTERNAL_FIELDS.map(field => field.key), 'request_id', 'website'].sort()); request.flush({ id: 'receipt' });
  });
  it('sends an optional free-text referral and preserves it when retrying a failed submission', () => {
    const referral = fixture.nativeElement.querySelector('input[placeholder="Nome de quem indicou você"]') as HTMLInputElement;
    expect(referral.placeholder).toBe('Nome de quem indicou você'); expect(referral.maxLength).toBe(200);
    expect(referral.closest('label')!.textContent).toContain('Indicação');
    expect(referral.closest('label')!.textContent).not.toContain('*');
    validForm(); referral.value = '  João D’Ávila  '; referral.dispatchEvent(new Event('input'));
    component.submit(); let request = http.expectOne(req => req.url.endsWith('/public-customer-registrations'));
    expect(request.request.body.referral_name).toBe('João D’Ávila');
    const id = request.request.body.request_id; request.error(new ProgressEvent('error')); fixture.detectChanges();
    expect(referral.value).toBe('  João D’Ávila  ');
    component.submit(); request = http.expectOne(req => req.url.endsWith('/public-customer-registrations'));
    expect(request.request.body.request_id).toBe(id); expect(request.request.body.referral_name).toBe('João D’Ávila'); request.flush({ id: 'receipt' });
  });
  it('accepts an empty referral and limits names to 200 characters', () => {
    const control = component.form.controls['referral_name'];
    validForm(); expect(control.valid).toBeTrue();
    control.setValue('ã'.repeat(200)); expect(control.valid).toBeTrue();
    control.setValue('ã'.repeat(201)); component.submit();
    expect(control.invalid).toBeTrue(); http.expectNone(req => req.url.endsWith('/public-customer-registrations'));
    control.setValue(''); component.submit();
    const request = http.expectOne(req => req.url.endsWith('/public-customer-registrations'));
    expect(request.request.body.referral_name).toBe(''); request.flush({ id: 'receipt' });
  });
  it('waits for successful persistence, blocks duplicate clicks, then thanks the user and clears sensitive data', () => {
    validForm(); component.submit(); component.submit(); fixture.detectChanges();
    expect(component.saved).toBeFalse(); expect(component.busy).toBeTrue();
    const request = http.expectOne(req => req.url.endsWith('/public-customer-registrations')); request.flush({ id: 'receipt' }); fixture.detectChanges();
    expect(component.saved).toBeTrue(); expect(fixture.nativeElement.textContent).toContain('Obrigado por preencher seus dados.');
    expect(fixture.nativeElement.querySelector('form')).toBeNull(); expect(component.form.value.cpf).toBeNull();
  });
  it('preserves data and retries the same idempotency key after a network failure', () => {
    validForm(); component.submit(); let request = http.expectOne(req => req.url.endsWith('/public-customer-registrations'));
    const id = request.request.body.request_id; request.error(new ProgressEvent('error'));
    expect(component.saved).toBeFalse(); expect(component.form.enabled).toBeTrue(); expect(component.form.value.cpf).toBe('52998224725');
    component.submit(); request = http.expectOne(req => req.url.endsWith('/public-customer-registrations')); expect(request.request.body.request_id).toBe(id);
    request.flush({ message: 'Erro de validação' }, { status: 400, statusText: 'Bad Request' });
    component.form.patchValue({ name: 'Maria atualizada' }); component.submit(); request = http.expectOne(req => req.url.endsWith('/public-customer-registrations'));
    expect(request.request.body.request_id).not.toBe(id); request.flush({ id: 'receipt' });
  });
  it('validates CPF digits, contact formats and optional fields', () => {
    expect(validExternalCPF('52998224725')).toBeTrue(); expect(validExternalCPF('11111111111')).toBeFalse(); expect(validExternalCPF('52998224724')).toBeFalse();
    for (const [field, invalid] of [['cpf', '52998224724'], ['postal_code', '123'], ['state', 'ZZ'], ['email', 'not-an-email'], ['phone', 'abc31999999999']] as const) {
      const validator = externalFieldValidator(field); expect(validator(new FormControl(invalid))).not.toBeNull();
    }
    for (const field of ['cpf', 'email', 'postal_code', 'state'] as const) expect(externalFieldValidator(field)(new FormControl(''))).toBeNull();
  });
});
