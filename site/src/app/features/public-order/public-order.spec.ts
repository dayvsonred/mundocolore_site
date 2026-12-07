import { TestBed, fakeAsync, tick } from '@angular/core/testing';
import { CommonModule } from '@angular/common';
import { ActivatedRoute, convertToParamMap } from '@angular/router';
import { HttpClientTestingModule, HttpTestingController } from '@angular/common/http/testing';
import { PublicOrderComponent } from './public-order.module';

describe('Public order', () => {
  it('loads without login, shows conference and never renders financial fields', fakeAsync(() => {
    TestBed.configureTestingModule({ declarations: [PublicOrderComponent], imports: [CommonModule, HttpClientTestingModule], providers: [
      { provide: ActivatedRoute, useValue: { snapshot: { paramMap: convertToParamMap({ token: 'test-token' }) } } }
    ] });
    const fixture = TestBed.createComponent(PublicOrderComponent); fixture.detectChanges(); tick();
    const http = TestBed.inject(HttpTestingController);
    const req = http.expectOne(r => r.url.endsWith('/public-orders/test-token'));
    expect(req.request.headers.has('Authorization')).toBeFalse();
    req.flush({ customer_name: 'MARIA', neighborhood: 'CENTRO', order_name: 'PEDIDO', checked_count: 1, total_count: 2,
      items: [{ description: 'ROUPA', code: '47107', color: '106', size: 'U', bipado: true }], price: 'SECRET_PRICE', value_cents: 123456 });
    fixture.detectChanges();
    const text = fixture.nativeElement.textContent;
    expect(text).toContain('MARIA'); expect(text).toContain('Bipado'); expect(text).toContain('1 de 2');
    expect(text).not.toContain('SECRET_PRICE'); expect(text).not.toContain('123456');
    fixture.destroy(); http.verify();
  }));
});
