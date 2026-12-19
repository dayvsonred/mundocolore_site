import { of } from 'rxjs';
import { ManualOrderExportDataService, ManualExportRequest } from './manual-order-export-data.service';
import { ManualOrdersService } from './manual-orders.service';

describe('ManualOrderExportDataService', () => {
  let api: jasmine.SpyObj<ManualOrdersService>;
  let service: ManualOrderExportDataService;
  const request = (overrides: Partial<ManualExportRequest> = {}): ManualExportRequest => ({
    clientId: 'c1', scope: 'all', filters: { code: '001', checked: 'true' }, selection: [], ...overrides
  });
  beforeEach(() => {
    api = jasmine.createSpyObj('ManualOrdersService', ['request']);
    api.request.and.callFake((_method: string, path: string) => of(path.endsWith('order-options')
      ? { orders: [{ order_id: 'o2' }, { order_id: 'o1' }, { order_id: 'o2' }] }
      : { order_id: path.includes('/o2/') ? 'o2' : 'o1', items: [{ id: 'server-unit' }] }) as any);
    service = new ManualOrderExportDataService(api);
  });
  it('loads complete documents in the existing order, deduplicates order IDs and ignores display filters', () => {
    let ids: string[] = [];
    service.documents(request()).subscribe(docs => ids = docs.map(doc => doc.order_id));
    expect(ids).toEqual(['o2', 'o1']);
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o2/clients/c1/document', undefined, {});
    expect(api.request.calls.count()).toBe(3);
  });
  it('uses all applied filters without a UI cursor or limit', () => {
    service.documents(request({ scope: 'filtered', orderId: 'o1' })).subscribe();
    expect(api.request).toHaveBeenCalledOnceWith('GET', '/orders-manual/o1/clients/c1/document', undefined, { code: '001', checked: 'true' });
  });
  it('sends only selected unit IDs grouped by order even outside the displayed filters', () => {
    service.documents(request({ scope: 'selected', orderId: 'other', selection: [
      { order_id: 'o1', id: 'i1' }, { order_id: 'o2', id: 'i2' }, { order_id: 'o1', id: 'i3' }
    ] })).subscribe();
    expect(api.request.calls.allArgs()).toEqual([
      ['POST', '/orders-manual/o1/clients/c1/document', { item_ids: ['i1', 'i3'] }],
      ['POST', '/orders-manual/o2/clients/c1/document', { item_ids: ['i2'] }]
    ]);
  });
  it('rejects an empty selection rather than exporting complete orders', () => {
    expect(() => service.documents(request({ scope: 'selected' }))).toThrowError(/primeira coluna/);
    expect(api.request).not.toHaveBeenCalled();
  });
  it('returns no documents for customers without orders', () => {
    api.request.and.returnValue(of({ orders: [] }));
    service.documents(request()).subscribe(docs => expect(docs).toEqual([]));
  });
  it('requests payment metadata only for the new model while preserving filters and selected identities', () => {
    service.documents(request({ scope: 'filtered', orderId: 'o1', includePaymentData: true })).subscribe();
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1/clients/c1/document', undefined, { code: '001', checked: 'true', include_payment_data: 'true' });
    api.request.calls.reset();
    service.documents(request({ scope: 'selected', includePaymentData: true, selection: [{ order_id: 'o2', id: 'i2' }] })).subscribe();
    expect(api.request).toHaveBeenCalledOnceWith('POST', '/orders-manual/o2/clients/c1/document', { item_ids: ['i2'], include_payment_data: true });
  });
});
