import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TestBed } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogModule, MatDialogRef } from '@angular/material/dialog';
import { NoopAnimationsModule } from '@angular/platform-browser/animations';
import { of, Subject, throwError } from 'rxjs';
import { ManualOrdersService, ManualRecord } from '../../../core/services/manual-orders.service';
import { CustomerMergeDialogComponent } from './customer-merge-dialog.component';
import { ManualItemCreateDialogComponent } from './manual-item-create-dialog.component';

describe('Customer operation dialogs', () => {
  let api: jasmine.SpyObj<ManualOrdersService>;
  let dialog: { close: jasmine.Spy; disableClose: boolean };
  let data: { clients: ManualRecord[]; client: ManualRecord; orderId: string; operationId?: string };
  const preview = { preview_token: 'token', item_count: 4, clients: [{ id: 'c1', name: 'MARIA', item_count: 2 }, { id: 'c2', name: 'ANA', item_count: 2 }], orders: [{ order_id: 'o1', order_name: 'VER5', item_count: 4 }], conflicts: [] };
  beforeEach(async () => {
    api = jasmine.createSpyObj('ManualOrdersService', ['request']);
    api.request.and.returnValue(of({ items: [{ id: 'o1', name: 'VER5' }], next_cursor: '' }));
    dialog = { close: jasmine.createSpy('close'), disableClose: false };
    data = { clients: [{ id: 'c1', name: 'MARIA' }, { id: 'c2', name: 'ANA' }] as ManualRecord[], client: { id: 'c1', name: 'MARIA' } as ManualRecord, orderId: 'o1' };
    await TestBed.configureTestingModule({ declarations: [CustomerMergeDialogComponent, ManualItemCreateDialogComponent],
      imports: [CommonModule, FormsModule, MatDialogModule, NoopAnimationsModule], providers: [
        { provide: ManualOrdersService, useValue: api }, { provide: MatDialogRef, useValue: dialog }, { provide: MAT_DIALOG_DATA, useValue: data }
      ] }).compileComponents();
  });
  it('requires a destination and only starts transferring after reviewing and confirming', () => {
    const fixture = TestBed.createComponent(CustomerMergeDialogComponent), component = fixture.componentInstance;
    component.submit(); expect(api.request).not.toHaveBeenCalled();
    component.targetId = 'c1'; api.request.and.returnValue(of(preview)); component.submit(); fixture.detectChanges();
    expect(component.canConfirm).toBeTrue(); expect(fixture.nativeElement.textContent).toContain('4 unidades');
    expect(api.request.calls.mostRecent().args[2]).toEqual(jasmine.objectContaining({ dry_run: true, client_ids: ['c1', 'c2'], target_id: 'c1' }));
    api.request.and.callFake((_method: string, path: string) => of(path === '/customers-manual/merge'
      ? { id: 'job1', target_id: 'c1', status: 'processing', moved_count: 0, position: 0, orders: [{}] }
      : { id: 'job1', target_id: 'c1', status: 'complete', moved_count: 2, position: 1, orders: [{}] }) as any);
    component.submit(true);
    expect(api.request).toHaveBeenCalledWith('POST', '/customers-manual/merge/job1');
    expect(dialog.close).toHaveBeenCalledWith({ refresh: true, completed: true, targetId: 'c1' });
  });
  it('invalidates the reviewed preview after choosing a different destination or receipt settings', () => {
    const fixture = TestBed.createComponent(CustomerMergeDialogComponent), component = fixture.componentInstance;
    component.targetId = 'c1'; api.request.and.returnValue(of({ ...preview, conflicts: [{ order_id: 'o1', order_name: 'VER5', options: [] }] }));
    component.submit(); expect(component.canConfirm).toBeFalse();
    component.settingsSources['o1'] = 'c2'; component.changed(); expect(component.canConfirm).toBeFalse();
    component.submit(); expect(component.canConfirm).toBeTrue();
    component.changed(true); expect(component.preview).toBeUndefined(); expect(component.settingsSources).toEqual({});
  });
  it('retains a resumable job and releases the dialog when a batch fails', () => {
    const fixture = TestBed.createComponent(CustomerMergeDialogComponent), component = fixture.componentInstance;
    api.request.and.returnValue(throwError(() => ({ error: { message: 'Falha temporária' } })));
    component.follow({ id: 'job1', target_id: 'c1', status: 'processing', moved_count: 80, position: 0, orders: [{ order_id: 'o1', order_name: 'VER5' }] });
    expect(component.job!.moved_count).toBe(80); expect(component.busy).toBeFalse(); expect(dialog.disableClose).toBeFalse();
    expect(component.error).toContain('Falha temporária'); component.close(); expect(dialog.close).toHaveBeenCalledWith({ refresh: true });
  });
  it('resumes a persisted operation from a customer row without asking for another merge selection', () => {
    data.operationId = 'saved-job';
    api.request.and.returnValue(of({ id: 'saved-job', target_id: 'c1', status: 'complete', moved_count: 100, position: 1, orders: [] }));
    TestBed.createComponent(CustomerMergeDialogComponent);
    expect(api.request).toHaveBeenCalledWith('GET', '/customers-manual/merge/saved-job');
    expect(dialog.close).toHaveBeenCalledWith(jasmine.objectContaining({ completed: true, targetId: 'c1' }));
  });
  it('loads all pages of available order groups, including groups the customer does not yet own', () => {
    api.request.and.callFake((_method: string, _path: string, _body: unknown, filters: Record<string, string>) => of(filters['cursor']
      ? { items: [{ id: 'o2', name: 'OUTRO' }], next_cursor: '' }
      : { items: [{ id: 'o1', name: 'VER5' }], next_cursor: 'next' }) as any);
    const fixture = TestBed.createComponent(ManualItemCreateDialogComponent), component = fixture.componentInstance;
    expect(component.orders.map(order => order.id)).toEqual(['o1', 'o2']); expect(component.busy).toBeFalse();
  });
  it('uses exact integer cents and requires valid quantity and price fields', () => {
    const component = TestBed.createComponent(ManualItemCreateDialogComponent).componentInstance;
    expect(component.money('23,90')).toBe(2390); expect(component.money('0,01')).toBe(1); expect(component.money('1.234,56')).toBeUndefined();
    expect(component.money('-1')).toBeUndefined(); expect(component.money('1,001')).toBeUndefined();
    component.form.code = '001'; component.form.color = '0001'; component.form.size = 'P'; expect(component.valid).toBeTrue();
    component.form.quantity = 1.5; expect(component.valid).toBeFalse(); component.form.quantity = 81; expect(component.valid).toBeFalse();
    component.form.quantity = 2; component.form.mode = 'manual'; component.form.spread = 1.001; expect(component.valid).toBeFalse();
  });
  it('previews manual cost and spread then confirms the same idempotent request without operational flags', () => {
    const fixture = TestBed.createComponent(ManualItemCreateDialogComponent), component = fixture.componentInstance;
    Object.assign(component.form, { code: '001', color: '002', size: 'P', cost: '23,90', csv: '25,00', mode: 'manual', spread: 30, quantity: 2 });
    api.request.calls.reset(); api.request.and.returnValue(of({ item: { cost_price_cents: 2390, sale_price_cents: 3107 }, item_count: 2, total_sale_price_cents: 6214, preview_token: 'item-token' }));
    component.submit(); const previewBody = api.request.calls.mostRecent().args[2] as any;
    expect(previewBody.cost_price_cents).toBe(2390); expect(previewBody.value_cents).toBe(2500); expect(previewBody.bipado).toBeUndefined();
    fixture.detectChanges(); expect(fixture.nativeElement.textContent).toContain('Confirmar inclusão');
    component.submit(true); const savedBody = api.request.calls.mostRecent().args[2] as any;
    expect(savedBody.request_id).toBe(previewBody.request_id); expect(savedBody.preview_token).toBe('item-token'); expect(savedBody.dry_run).toBeFalse();
    expect(dialog.close).toHaveBeenCalledWith({ saved: true });
  });
  it('invalidates the item preview on edits and treats a conflict as requiring a new review', () => {
    const component = TestBed.createComponent(ManualItemCreateDialogComponent).componentInstance;
    Object.assign(component.form, { code: '001', color: '002', size: 'P' });
    api.request.and.returnValue(of({ preview_token: 'old', item: {}, item_count: 1, total_sale_price_cents: 0 })); component.submit();
    component.changed(); expect(component.preview).toBeUndefined(); component.submit();
    api.request.and.returnValue(throwError(() => ({ status: 409, error: { message: 'Dados alterados' } }))); component.submit(true);
    expect(component.preview).toBeUndefined(); expect(component.busy).toBeFalse(); expect(dialog.disableClose).toBeFalse();
  });
  it('cancels observation when destroyed without sending additional batches', () => {
    const component = TestBed.createComponent(CustomerMergeDialogComponent).componentInstance, pending = new Subject<any>();
    api.request.and.returnValue(pending); component.follow({ id: 'job1', target_id: 'c1', status: 'processing', moved_count: 0, position: 0, orders: [] });
    component.ngOnDestroy(); pending.next({ id: 'job1', status: 'processing' }); expect(api.request.calls.count()).toBe(1);
  });
});
