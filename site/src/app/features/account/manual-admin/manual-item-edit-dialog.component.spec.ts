import { ComponentFixture, TestBed } from '@angular/core/testing';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import { of, Subject, throwError } from 'rxjs';
import { ManualItemEditDialogComponent } from './manual-item-edit-dialog.component';
import { ManualOrdersService } from '../../../core/services/manual-orders.service';

describe('ManualItemEditDialogComponent', () => {
  let component: ManualItemEditDialogComponent;
  let fixture: ComponentFixture<ManualItemEditDialogComponent>;
  let api: jasmine.SpyObj<ManualOrdersService>;
  let dialog: { close: jasmine.Spy; disableClose: boolean };
  const item = { id: 'i1', code: '47107', color: '106', size: 'P', client_name: 'Maria', revision: 3, cost_price_cents: 1000, sale_price_cents: 1300, invoices: [] };
  beforeEach(async () => {
    api = jasmine.createSpyObj<ManualOrdersService>('ManualOrdersService', ['request']);
    dialog = { close: jasmine.createSpy('close'), disableClose: false };
    await TestBed.configureTestingModule({
      declarations: [ManualItemEditDialogComponent], imports: [CommonModule, FormsModule, MatDialogModule, NoopAnimationsModule],
      providers: [
        { provide: ManualOrdersService, useValue: api }, { provide: MatDialogRef, useValue: dialog },
        { provide: MAT_DIALOG_DATA, useValue: { order: { id: 'o1', name: 'VER5' }, item } }
      ]
    }).compileComponents();
    fixture = TestBed.createComponent(ManualItemEditDialogComponent); component = fixture.componentInstance; fixture.detectChanges();
  });
  it('requires changes and a reason, and cancel leaves the original untouched', () => {
    component.submit(); expect(api.request).not.toHaveBeenCalled();
    component.form.code = '99999'; component.submit(); expect(api.request).not.toHaveBeenCalled();
    component.form.reason = 'Correção do CSV'; expect(component.valid).toBeTrue();
    component.close(); expect(item.code).toBe('47107'); expect(dialog.close).toHaveBeenCalledWith(undefined);
  });
  it('previews before confirming and invalidates the preview on further edits', () => {
    component.form.size = 'M'; component.form.reason = 'Tamanho incorreto';
    component.submit(true); expect(api.request).not.toHaveBeenCalled();
    api.request.and.returnValue(of({ before: item, item: { ...item, size: 'M', cost_price_cents: 900 }, preview_token: 'token' }));
    component.submit(); fixture.detectChanges();
    expect(api.request).toHaveBeenCalledWith('PATCH', '/orders-manual/o1/items/i1', {
      code: '47107', color: '106', size: 'M', reason: 'Tamanho incorreto', expected_revision: 3, dry_run: true
    });
    expect(dialog.close).not.toHaveBeenCalled();
    expect(fixture.nativeElement.textContent).toContain('Confira antes de confirmar');
    expect(fixture.nativeElement.textContent).toContain('Confirmar alteração');
    component.changed(); expect(component.preview).toBeUndefined();
    component.submit(); component.submit(true);
    expect(api.request.calls.mostRecent().args[2]).toEqual(jasmine.objectContaining({ dry_run: false, preview_token: 'token', expected_revision: 3 }));
    expect(dialog.close).toHaveBeenCalledWith({ saved: true });
  });
  it('blocks double submits and dismissal during the save', () => {
    const pending = new Subject<any>(); api.request.and.returnValue(pending);
    component.form.size = 'M'; component.form.reason = 'Correção'; component.submit(); component.submit(); component.close();
    expect(api.request.calls.count()).toBe(1); expect(dialog.disableClose).toBeTrue(); expect(dialog.close).not.toHaveBeenCalled();
    pending.next({ item, before: item, preview_token: 't' }); pending.complete(); expect(component.busy).toBeFalse();
  });
  it('keeps user inputs on failure and requires a reload after a conflict', () => {
    component.form.size = 'M'; component.form.reason = 'Correção';
    api.request.and.returnValue(throwError(() => ({ status: 500, error: { message: 'Falha temporária' } })));
    component.submit(); expect(component.form.size).toBe('M'); expect(component.error).toBe('Falha temporária'); expect(component.busy).toBeFalse();
    api.request.and.returnValue(throwError(() => ({ status: 409, error: { message: 'Item alterado. Atualize.' } })));
    component.submit(); expect(component.conflict).toBeTrue(); expect(component.preview).toBeUndefined();
    api.request.calls.reset(); component.submit(); expect(api.request).not.toHaveBeenCalled();
    component.close(); expect(dialog.close).toHaveBeenCalledWith({ refresh: true });
  });
});
