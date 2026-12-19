import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialog, MatDialogRef } from '@angular/material/dialog';
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import { RouterTestingModule } from '@angular/router/testing';
import { Subject, of, throwError } from 'rxjs';
import { SharedModule } from '../../../shared/shared.module';
import { ExternalRegistration, EXTERNAL_FIELDS } from '../../../core/services/external-registration.model';
import { ExternalRegistrationsService } from '../../../core/services/external-registrations.service';
import { ManualRecord } from '../../../core/services/manual-orders.service';
import { ExternalRegistrationLinkDialogComponent } from './external-registration-link-dialog.component';
import { ExternalRegistrationsComponent } from './external-registrations.component';

function submission(): ExternalRegistration {
  return { ...Object.fromEntries(EXTERNAL_FIELDS.map(field => [field.key, ''])), id: 'a'.repeat(32), revision: 1, status: 'pending', created_at: '2026-12-10T12:00:00Z',
    name: 'Maria Silva', phone: '31999999999', cpf: '52998224725', street: 'Rua Nova', city: 'Belo Horizonte' } as ExternalRegistration;
}
describe('External registration admin review', () => {
  let fixture: ComponentFixture<ExternalRegistrationLinkDialogComponent>, component: ExternalRegistrationLinkDialogComponent;
  let api: jasmine.SpyObj<ExternalRegistrationsService>, dialog: jasmine.SpyObj<MatDialogRef<ExternalRegistrationLinkDialogComponent>>;
  const customer = () => ({ id: 'client-1', name: 'MARIA', phone: '31911111111', revision: 7, installments: 3, complement: 'Casa' } as ManualRecord);
  beforeEach(async () => {
    api = jasmine.createSpyObj('api', ['detail', 'customer', 'customers', 'link', 'list']); dialog = jasmine.createSpyObj('dialog', ['close']);
    api.detail.and.returnValue(of(submission())); api.customer.and.returnValue(of(customer())); api.customers.and.returnValue(of({ items: [customer()], next_cursor: '' }));
    await TestBed.configureTestingModule({ imports: [SharedModule, NoopAnimationsModule, RouterTestingModule], declarations: [ExternalRegistrationLinkDialogComponent],
      providers: [{ provide: ExternalRegistrationsService, useValue: api }, { provide: MAT_DIALOG_DATA, useValue: { id: 'a'.repeat(32) } }, { provide: MatDialogRef, useValue: dialog }] }).compileComponents();
    fixture = TestBed.createComponent(ExternalRegistrationLinkDialogComponent); component = fixture.componentInstance; fixture.detectChanges();
  });
  afterEach(() => fixture.destroy());
  it('requires an explicit customer choice and a review before confirming', () => {
    component.confirm(); expect(api.link).not.toHaveBeenCalled();
    component.choose(customer()); fixture.detectChanges(); expect(component.selectedFields).toEqual(['cpf', 'street', 'city']);
    expect(component.choices.name).toBeFalse(); expect(component.choices.phone).toBeFalse(); expect(component.choices.complement).toBeFalse();
    expect(fixture.nativeElement.querySelectorAll('.comparison tbody tr').length).toBe(12);
    component.confirm(); expect(api.link).not.toHaveBeenCalled();
  });
  it('submits only approved fields with both revisions and closes after successful persistence', () => {
    component.choose(customer()); component.choices.phone = true; component.reviewed = true;
    const result = new Subject<ExternalRegistration>(); api.link.and.returnValue(result);
    component.confirm(); component.confirm();
    expect(api.link).toHaveBeenCalledOnceWith(submission(), customer(), ['phone', 'cpf', 'street', 'city']);
    expect(dialog.disableClose).toBeTrue(); expect(dialog.close).not.toHaveBeenCalled();
    result.next({ ...submission(), status: 'linked' }); result.complete(); expect(dialog.close).toHaveBeenCalledWith(true);
  });
  it('resets the review after field changes and blocks stale data until refreshed', () => {
    component.choose(customer()); component.reviewed = true; component.changed(); expect(component.reviewed).toBeFalse();
    component.reviewed = true; api.link.and.returnValue(throwError(() => ({ status: 409, error: { message: 'Dados alterados' } }))); component.confirm();
    expect(component.stale).toBeTrue(); expect(component.reviewed).toBeFalse(); expect(component.error).toBe('Dados alterados');
    component.reviewed = true; component.confirm(); expect(api.link.calls.count()).toBe(1);
    component.refresh(); expect(component.customer).toBeUndefined(); expect(component.stale).toBeFalse(); expect(component.reviewed).toBeFalse();
  });
  it('shows the referral and requires approval before replacing an existing one', () => {
    const received = { ...submission(), referral_name: 'João D’Ávila' };
    const target = { ...customer(), referral_name: 'Ana' };
    api.detail.and.returnValue(of(received)); api.customer.and.returnValue(of(target));
    component.refresh(); component.choose(target); fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('Indicação'); expect(fixture.nativeElement.textContent).toContain('João D’Ávila');
    expect(component.choices.referral_name).toBeFalse(); expect(component.selectedFields).not.toContain('referral_name');
    component.choices.referral_name = true; component.reviewed = true; api.link.and.returnValue(of({ ...received, status: 'linked' }));
    component.confirm(); expect(api.link).toHaveBeenCalledWith(received, target, ['cpf', 'street', 'city', 'referral_name']);
  });
  it('preselects a received referral only when the customer has none', () => {
    api.detail.and.returnValue(of({ ...submission(), referral_name: 'João' }));
    component.choose(customer()); expect(component.choices.referral_name).toBeTrue();
  });
  it('shows an already linked submission as history and refuses another link', () => {
    api.detail.and.returnValue(of({ ...submission(), status: 'linked', client_id: 'client-1', linked_customer_name: 'MARIA' }));
    component.refresh(); fixture.detectChanges(); expect(fixture.nativeElement.textContent).toContain('Preenchimento vinculado a MARIA');
    component.choose(customer()); expect(api.customer).not.toHaveBeenCalled(); component.confirm(); expect(api.link).not.toHaveBeenCalled();
  });
  it('rejects archived customers and keeps applied customer filters when loading more', () => {
    api.customer.and.returnValue(of({ ...customer(), merged_into: 'another' })); component.choose(customer()); expect(component.customer).toBeUndefined();
    component.filters = { name: 'Maria', cpf: '529' }; api.customers.and.returnValue(of({ items: [customer()], next_cursor: 'page2' })); component.search();
    component.filters['name'] = 'unapplied'; component.search(true);
    expect(api.customers).toHaveBeenCalledWith({ name: 'Maria', cpf: '529', cursor: 'page2' });
  });
});
describe('External registration admin list', () => {
  it('opens the selected submission and paginates with applied filters', () => {
    const api = jasmine.createSpyObj<ExternalRegistrationsService>('api', ['list']); const dialog = jasmine.createSpyObj<MatDialog>('dialog', ['open']);
    api.list.and.returnValue(of({ items: [submission()], next_cursor: 'page2' }));
    const closed = new Subject<boolean>(); dialog.open.and.returnValue({ afterClosed: () => closed } as any);
    const component = new ExternalRegistrationsComponent(api, dialog); component.filters = { name: 'Maria', status: 'pending' }; component.ngOnInit();
    component.filters['name'] = 'unapplied'; component.load(true); expect(api.list).toHaveBeenCalledWith({ name: 'Maria', status: 'pending', cursor: 'page2' });
    component.open(submission()); expect(dialog.open).toHaveBeenCalledWith(ExternalRegistrationLinkDialogComponent, jasmine.objectContaining({ data: { id: 'a'.repeat(32) } }));
    closed.next(true); expect(component.message).toContain('vinculado'); component.ngOnDestroy();
  });
});
