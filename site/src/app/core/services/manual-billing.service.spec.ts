import { of } from 'rxjs';
import { BillingActionRequest, ManualBillingService, whatsappPhone, whatsappMessageLink } from './manual-billing.service';
import { ManualOrdersService } from './manual-orders.service';

describe('Manual billing API and links', () => {
  it('normalizes Brazilian and international numbers without confusing Brazilian DDD 55 with the country prefix', () => {
    expect(whatsappPhone('(31) 99999-9999')).toBe('5531999999999'); expect(whatsappPhone('(55) 99999-9999')).toBe('5555999999999');
    expect(whatsappPhone('+55 31 99999-9999')).toBe('5531999999999'); expect(whatsappPhone('005531999999999')).toBe('5531999999999');
    expect(whatsappPhone('+1 202 555 0100')).toBe('12025550100'); expect(whatsappPhone('abc11999999999')).toBe(''); expect(whatsappPhone('123')).toBe('');
  });
  it('encodes the exact preview, including newlines, emoji, PIX and ampersands, into the official HTTPS link', () => {
    const text = '🌸 Olá!\nPIX: a+b@example.com & R$ 15,36'; const url = new URL(whatsappMessageLink('31999999999', text));
    expect(url.origin).toBe('https://wa.me'); expect(url.searchParams.get('text')).toBe(text); expect(whatsappMessageLink('javascript:alert(1)', text)).toBe('');
  });
  it('reads every persisted record page, including an empty intermediate page', () => {
    const api = jasmine.createSpyObj<ManualOrdersService>('api', ['request']); const service = new ManualBillingService(api);
    api.request.and.callFake((_method: string, _path: string, _body?: unknown, query?: Record<string, string>): any => of({
      items: query?.['cursor'] === 'middle' ? [] : [{ event_id: query?.['cursor'] || 'first' }], next_cursor: !query?.['cursor'] ? 'middle' : query['cursor'] === 'middle' ? 'last' : ''
    }));
    service.records('order/1').subscribe(rows => expect(rows.map(row => row.event_id)).toEqual(['first', 'last']));
    expect(api.request.calls.first().args[1]).toBe('/orders-manual/order%2F1/billing-records'); expect(api.request.calls.count()).toBe(3);
  });
  it('uses the administrative manual-order/customer endpoints for saved keys, contacts and history', () => {
    const api = jasmine.createSpyObj<ManualOrdersService>('api', ['request']); api.request.and.returnValue(of({ items: [] })); const service = new ManualBillingService(api);
    service.keys().subscribe(); service.contacts('c1').subscribe(); service.history('o1', 'next').subscribe();
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/billing/pix-keys');
    expect(api.request).toHaveBeenCalledWith('GET', '/customers-manual/c1/whatsapp-contacts');
    expect(api.request).toHaveBeenCalledWith('GET', '/orders-manual/o1/billing-actions', undefined, { limit: '20', cursor: 'next' });
  });
  it('resumes pending server batches with the same request and emits only the completed action', () => {
    const api = jasmine.createSpyObj<ManualOrdersService>('api', ['request']); const service = new ManualBillingService(api);
    let calls = 0; api.request.and.callFake((): any => of({ id: 'action-id', status: ++calls < 3 ? 'pending' : 'complete' }));
    const input = { request_id: 'action-id' } as BillingActionRequest; const emitted: string[] = [];
    service.record('o1', input).subscribe(action => emitted.push(action.status!));
    expect(emitted).toEqual(['complete']); expect(api.request.calls.count()).toBe(3);
    expect(api.request.calls.allArgs().every(args => args[2] === input)).toBeTrue();
  });
});
