import { Subject, of, throwError } from 'rxjs';
import { completeOrderFixture } from '../../../testing/manual-complete-order.fixture';
import { CompleteManualOrder, ManualOrderCompleteService } from './manual-order-complete.service';
import { ManualOrdersService } from './manual-orders.service';

describe('Complete manual order queries', () => {
  let api: jasmine.SpyObj<ManualOrdersService>, service: ManualOrderCompleteService;
  beforeEach(() => { api = jasmine.createSpyObj('api', ['request']); service = new ManualOrderCompleteService(api); });
  it('reads all pages, even an empty intermediate page, and requests each customer once without table filters', () => {
    const order = completeOrderFixture();
    api.request.and.callFake((_method: string, path: string, _body?: unknown, filters?: Record<string, string>): any => {
      if (path.includes('/clients/')) return of(order.documents[path.includes('/c1/') ? 0 : 1]);
      const cursor = filters?.['cursor'];
      return of({ record: order.order, items: filters?.['limit'] === '1' ? [] : cursor === 'next' ? [] : cursor === 'last' ? [order.items[1]] : [order.items[0]],
        next_cursor: filters?.['limit'] === '1' || cursor === 'last' ? '' : cursor === 'next' ? 'last' : 'next' });
    });
    let result: CompleteManualOrder | undefined;
    service.load('o1', true).subscribe(value => result = value);
    expect(result?.items.map(item => item.id)).toEqual(['i1', 'i2']);
    expect(result?.documents.map(doc => doc.client_id)).toEqual(['c1', 'c2']);
    expect(api.request.calls.count()).toBe(6);
    expect(api.request.calls.allArgs()[0]).toEqual(['GET', '/orders-manual/o1', undefined, { limit: '100', cursor: '' }]);
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1/clients/c2/document', undefined, { include_payment_data: 'true' });
  });
  it('does not request payment documents for normal exports', () => {
    const data = completeOrderFixture();
    api.request.and.returnValue(of({ record: data.order, items: data.items, next_cursor: '' }));
    service.load('o1').subscribe(value => expect(value.documents).toEqual([]));
    expect(api.request.calls.count()).toBe(2);
  });
  it('rejects changed revisions instead of emitting a partial order', () => {
    const data = completeOrderFixture(); let calls = 0, emitted = false, error = '';
    api.request.and.callFake((): any => of({ record: { ...data.order, revision: ++calls }, items: data.items, next_cursor: '' }));
    service.load('o1').subscribe({ next: () => emitted = true, error: e => error = e.message });
    expect(emitted).toBeFalse(); expect(error).toContain('alterado');
  });
  it('rejects missing units or changed prices in the payment documents', () => {
    const data = completeOrderFixture(); data.documents[0].items = [];
    api.request.and.callFake((_method: string, path: string): any => of(path.includes('/clients/') ? data.documents[0] : { record: data.order, items: data.items, next_cursor: '' }));
    let error = ''; service.load('o1', true).subscribe({ error: e => error = e.message });
    expect(error).toContain('mudaram');
  });
  it('does not silently export after a failed page and supports cancellation', () => {
    const data = completeOrderFixture(), next = new Subject<any>();
    api.request.and.callFake((_method: string, _path: string, _body?: unknown, filters?: Record<string, string>): any => filters?.['cursor'] ? next :
      of({ record: data.order, items: [data.items[0]], next_cursor: 'more' }));
    let emitted = false; const sub = service.load('o1', true).subscribe(() => emitted = true);
    sub.unsubscribe(); next.next({ record: data.order, items: [], next_cursor: '' });
    expect(emitted).toBeFalse(); expect(api.request.calls.count()).toBe(2);
    api.request.and.returnValue(throwError(() => new Error('Falha na página')));
    let error = ''; service.load('o1').subscribe({ error: e => error = e.message }); expect(error).toBe('Falha na página');
  });
  it('loads the order selector through the end of the list', () => {
    api.request.and.callFake((_method: string, _path: string, _body?: unknown, filters?: Record<string, string>): any => of({
      items: [{ id: filters?.['cursor'] ? 'o2' : 'o1' }], next_cursor: filters?.['cursor'] ? '' : 'more'
    }));
    service.orders().subscribe(orders => expect(orders.map(order => order.id)).toEqual(['o1', 'o2']));
  });
});
