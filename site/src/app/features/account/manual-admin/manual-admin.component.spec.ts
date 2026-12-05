import { ComponentFixture, TestBed } from '@angular/core/testing';
import { FormsModule } from '@angular/forms';
import { CommonModule } from '@angular/common';
import { ActivatedRoute } from '@angular/router';
import { of } from 'rxjs';
import { ManualAdminComponent } from './manual-admin.component';
import { ManualOrdersService, ManualRecord } from '../../../core/services/manual-orders.service';
import { ProductService } from '../../../core/services/product.service';

describe('ManualAdminComponent', () => {
  let component: ManualAdminComponent;
  let fixture: ComponentFixture<ManualAdminComponent>;
  let api: jasmine.SpyObj<ManualOrdersService>;
  beforeEach(async () => {
    api = jasmine.createSpyObj<ManualOrdersService>('ManualOrdersService', ['request']);
    api.request.and.returnValue(of({ items: [], next_cursor: '' }));
    await TestBed.configureTestingModule({
      declarations: [ManualAdminComponent], imports: [CommonModule, FormsModule],
      providers: [
        { provide: ManualOrdersService, useValue: api },
        { provide: ActivatedRoute, useValue: { data: of({ view: 'customers-manual' }) } },
        { provide: ProductService, useValue: { getBrands: () => of([]), getCollections: () => of([]) } }
      ]
    }).compileComponents();
    fixture = TestBed.createComponent(ManualAdminComponent); component = fixture.componentInstance;
    fixture.detectChanges();
  });
  it('renders the draft editor with address, neighborhood and telephone', () => {
    component.openCustomer(); fixture.detectChanges();
    const text = fixture.nativeElement.textContent;
    expect(text).toContain('Clientes manuais'); expect(text).toContain('Bairro');
    expect(text).toContain('Telefone / WhatsApp'); expect(text).toContain('Logradouro');
    expect(component.customer?.status).toBe('draft');
  });
  it('requires explicit selection of existing customers and rejects CSV errors', () => {
    component.preview = { already_imported: false,
      preview: { total_rows: 2, rows: [], clients: ['MARIA'], errors: [], repeated_rows: 1 },
      client_candidates: { MARIA: [{ id: 'c1', name: 'MARIA' } as ManualRecord] } };
    expect(component.ready).toBeFalse(); component.resolutions['MARIA'] = 'c1';
    expect(component.ready).toBeTrue(); component.preview.preview!.errors.push('Valor ausente');
    expect(component.ready).toBeFalse();
  });
  it('saves a customer through the manual endpoint without checkout data', () => {
    component.customer = { id: 'c1', name: 'MARIA', phone: '31999999999', neighborhood: 'CENTRO', status: 'draft' } as ManualRecord;
    api.request.and.returnValue(of(component.customer)); component.saveCustomer();
    const call = api.request.calls.allArgs().find(args => args[0] === 'PATCH');
    expect(call?.[1]).toBe('/customers-manual/c1');
    expect((call?.[2] as Record<string, string>)['neighborhood']).toBe('CENTRO');
    expect((call?.[2] as Record<string, string>)['status']).toBe('draft');
  });
  it('does not submit an invalid CSV', () => {
    api.request.calls.reset(); component.fileBody = { content_base64: 'dGVzdA==' };
    component.preview = { already_imported: false, preview: { total_rows: 1, rows: [], clients: [], errors: ['Linha 2: valor ausente'], repeated_rows: 0 } };
    component.confirmImport(); expect(api.request).not.toHaveBeenCalled();
  });
});
