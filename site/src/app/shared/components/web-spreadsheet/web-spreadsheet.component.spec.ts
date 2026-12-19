import { Component } from '@angular/core';
import { CommonModule, registerLocaleData } from '@angular/common';
import localePt from '@angular/common/locales/pt';
import { FormsModule } from '@angular/forms';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { WebSpreadsheetComponent } from './web-spreadsheet.component';
import { WebSpreadsheetData } from './web-spreadsheet.model';

function sampleData(count = 3): WebSpreadsheetData {
  return {
    columns: [{ label: 'Pedido', kind: 'text', width: 130 }, { label: 'Roupa', kind: 'text', width: 110 }, { label: 'Venda', kind: 'money', width: 130 }],
    rows: Array.from({ length: count }, (_, i) => ['VER5', `00${i}`, 2390 + i]),
    summary: { count, costCents: 2390, csvCents: 2390, saleCents: 3346, scope: 'Pedido completo' }
  };
}
@Component({ template: '<app-web-spreadsheet [data]="data" (closed)="closed = true"></app-web-spreadsheet>' })
class HostComponent { data = sampleData(); closed = false; }

describe('WebSpreadsheetComponent', () => {
  let fixture: ComponentFixture<HostComponent>, component: WebSpreadsheetComponent, grid: HTMLDivElement;
  beforeEach(async () => {
    registerLocaleData(localePt, 'pt-BR');
    await TestBed.configureTestingModule({ declarations: [HostComponent, WebSpreadsheetComponent], imports: [CommonModule, FormsModule] }).compileComponents();
    fixture = TestBed.createComponent(HostComponent); fixture.detectChanges();
    component = fixture.debugElement.query(By.directive(WebSpreadsheetComponent)).componentInstance;
    grid = fixture.nativeElement.querySelector('.viewport');
    spyOn(grid, 'setPointerCapture'); spyOn(grid, 'hasPointerCapture').and.returnValue(false);
  });
  function point(row: number, column: number): Element {
    return grid.querySelector(`[data-row="${row}"][data-column="${column}"]`)!;
  }
  function drag(fromRow: number, fromColumn: number, toRow: number, toColumn: number): void {
    const hit = spyOn(document, 'elementFromPoint').and.returnValue(point(fromRow, fromColumn));
    grid.dispatchEvent(new PointerEvent('pointerdown', { pointerId: 1, button: 0 }));
    hit.and.returnValue(point(toRow, toColumn));
    grid.dispatchEvent(new PointerEvent('pointermove', { pointerId: 1 }));
    grid.dispatchEvent(new PointerEvent('pointerup', { pointerId: 1 })); fixture.detectChanges();
  }
  it('renders compact headers, data, Brazilian summary and read-only status', () => {
    expect(grid.querySelector('.letters')!.textContent).toContain('A');
    expect(grid.querySelector('.field-names')!.textContent).toContain('Pedido');
    expect(point(0, 2).textContent).toBe('23,90'); expect(point(0, -1).textContent).toBe('2');
    expect(fixture.nativeElement.textContent).toContain('33,46'); expect(grid.getAttribute('aria-readonly')).toBe('true');
    expect(grid.querySelector('input')).toBeNull();
  });
  it('selects a cell and an entire mouse rectangle, including reverse dragging', () => {
    drag(2, 2, 0, 0);
    expect(component.selection).toEqual({ top: 0, bottom: 2, left: 0, right: 2 });
    expect(grid.querySelectorAll('td.selected').length).toBe(9);
  });
  it('selects a single cell and extends it with Shift+click', () => {
    const hit = spyOn(document, 'elementFromPoint').and.returnValue(point(0, 0));
    grid.dispatchEvent(new PointerEvent('pointerdown', { pointerId: 1, button: 0 }));
    grid.dispatchEvent(new PointerEvent('pointerup', { pointerId: 1 }));
    expect(component.selection).toEqual({ top: 0, bottom: 0, left: 0, right: 0 });
    hit.and.returnValue(point(2, 1));
    grid.dispatchEvent(new PointerEvent('pointerdown', { pointerId: 1, button: 0, shiftKey: true }));
    grid.dispatchEvent(new PointerEvent('pointerup', { pointerId: 1 }));
    expect(component.selection).toEqual({ top: 0, bottom: 2, left: 0, right: 1 });
  });
  it('selects complete rows from row numbers', () => {
    drag(0, -1, 1, -1);
    expect(component.selection).toEqual({ top: 0, bottom: 1, left: 0, right: 2 });
    expect(component.rowSelected(0)).toBeTrue();
  });
  it('selects complete columns from letters', () => {
    drag(-1, 1, -1, 2);
    expect(component.selection).toEqual({ top: 0, bottom: 2, left: 1, right: 2 });
    expect(component.columnSelected(1)).toBeTrue();
  });
  it('selects all from the corner and Ctrl+A and clears with Escape', () => {
    drag(-1, -1, -1, -1); expect(component.selection).toEqual(component.allRange);
    component.keyDown(new KeyboardEvent('keydown', { key: 'Escape' })); expect(component.selection).toBeUndefined();
    component.keyDown(new KeyboardEvent('keydown', { key: 'a', ctrlKey: true })); expect(component.selection).toEqual(component.allRange);
  });
  it('expands and shrinks a keyboard selection', () => {
    component.keyDown(new KeyboardEvent('keydown', { key: 'ArrowRight' }));
    expect(component.selection).toEqual({ top: 0, bottom: 0, left: 0, right: 0 });
    component.keyDown(new KeyboardEvent('keydown', { key: 'ArrowRight', shiftKey: true }));
    expect(component.selection!.right).toBe(1);
    component.keyDown(new KeyboardEvent('keydown', { key: 'ArrowLeft', shiftKey: true }));
    expect(component.selection!.right).toBe(0);
  });
  it('resizes a column with pointer or keyboard without modifying data', () => {
    const before = JSON.stringify(component.data);
    component.resizeColumn(new PointerEvent('pointerdown', { button: 0, pointerId: 1, clientX: 100 }), 0);
    component.pointerMove(new PointerEvent('pointermove', { pointerId: 1, clientX: 160 }));
    component.pointerUp(new PointerEvent('pointerup', { pointerId: 1 }));
    expect(component.widths[0]).toBe(190);
    component.resizeByKeyboard(new KeyboardEvent('keydown', { key: 'ArrowLeft' }), 0);
    expect(component.widths[0]).toBe(174); expect(JSON.stringify(component.data)).toBe(before);
  });
  it('copies only the selected data via the browser copy event, with optional headers', () => {
    component.selection = { top: 0, bottom: 1, left: 1, right: 2 }; component.includeHeaders = false;
    const clipboard = new DataTransfer();
    const event = new ClipboardEvent('copy', { clipboardData: clipboard, cancelable: true });
    component.onCopy(event);
    expect(event.defaultPrevented).toBeTrue();
    expect(clipboard.getData('text/plain')).toBe('000\t23,90\n001\t23,91');
    expect(clipboard.getData('text/html')).toContain('x:str');
    component.includeHeaders = true; component.onCopy(event);
    expect(clipboard.getData('text/plain')).toContain('Roupa\tVenda\n');
  });
  it('copies all rows including those not rendered in the virtual viewport', async () => {
    fixture.componentInstance.data = sampleData(10000); fixture.detectChanges();
    expect(grid.querySelectorAll('tbody tr').length).toBeLessThan(60);
    component.includeHeaders = false;
    const write = jasmine.createSpy('write').and.resolveTo(undefined);
    spyOnProperty(navigator, 'clipboard', 'get').and.returnValue({ write } as unknown as Clipboard);
    await component.copy(true);
    const item = write.calls.mostRecent().args[0][0] as ClipboardItem;
    const text = await (await item.getType('text/plain')).text();
    expect(text.split('\n').length).toBe(10000); expect(text).toContain('009999');
    grid.scrollTop = 140000; component.updateVisibleRows(); fixture.detectChanges();
    expect(component.visibleRows[0].index).toBeGreaterThan(4900);
    expect(grid.querySelectorAll('tbody tr').length).toBeLessThan(60);
  });
  it('falls back to writeText if rich clipboard content is rejected', async () => {
    const writeText = jasmine.createSpy('writeText').and.resolveTo(undefined);
    spyOnProperty(navigator, 'clipboard', 'get').and.returnValue({ write: () => Promise.reject(new Error('unsupported')), writeText } as unknown as Clipboard);
    component.selection = { top: 0, bottom: 0, left: 1, right: 1 }; component.includeHeaders = false;
    await component.copy(false); expect(writeText).toHaveBeenCalledWith('000'); expect(component.status).toContain('copiada');
  });
  it('offers selected manual TSV when clipboard access is unavailable', async () => {
    spyOnProperty(navigator, 'clipboard', 'get').and.returnValue(undefined as unknown as Clipboard);
    await component.copy(true);
    const textarea = fixture.nativeElement.querySelector('textarea') as HTMLTextAreaElement;
    expect(textarea.value).toContain('Roupa'); expect(textarea.selectionEnd).toBe(textarea.value.length);
    expect(component.status).toContain('Ctrl + C');
  });
  it('resets selection and scroll on replacement and emits close', () => {
    component.selection = component.allRange; grid.scrollTop = 50;
    fixture.componentInstance.data = sampleData(1); fixture.detectChanges();
    expect(component.selection).toBeUndefined(); expect(grid.scrollTop).toBe(0);
    const close = Array.from(fixture.nativeElement.querySelectorAll('button') as NodeListOf<HTMLButtonElement>).find(button => button.textContent!.includes('Fechar'))!;
    close.click(); expect(fixture.componentInstance.closed).toBeTrue();
  });
  it('shows an empty result with disabled copy controls', () => {
    fixture.componentInstance.data = sampleData(0); fixture.detectChanges();
    expect(grid.textContent).toContain('Nenhum item');
    expect((fixture.nativeElement.querySelector('button') as HTMLButtonElement).disabled).toBeTrue();
  });
  it('renders and copies a selected hidden row from a compact row source', () => {
    const rowAt = jasmine.createSpy('rowAt').and.returnValue(['VER5', '004703', 2390]);
    fixture.componentInstance.data = { ...sampleData(0), rowSource: { length: 360000, rowAt } }; fixture.detectChanges();
    expect(component.totalRows).toBe(360000); expect(rowAt.calls.count()).toBeLessThan(60); expect(grid.querySelectorAll('tbody tr').length).toBeLessThan(60);
    component.selection = { top: 359999, bottom: 359999, left: 0, right: 2 }; component.includeHeaders = false;
    const clipboard = new DataTransfer(); component.onCopy(new ClipboardEvent('copy', { clipboardData: clipboard, cancelable: true }));
    expect(clipboard.getData('text/plain')).toBe('VER5\t004703\t23,90'); expect(rowAt).toHaveBeenCalledWith(359999);
  });
  it('renders configurable payment title, notices and totals without the legacy cost/CSV summary', () => {
    fixture.componentInstance.data = { ...sampleData(1), title: 'Planilha de pagamento do pedido', notices: ['Data não configurada.'],
      summaryItems: [{ label: 'Unidades exportadas', value: 1, kind: 'count' }, { label: 'Total das parcelas', value: 1000, kind: 'money' }] };
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('Planilha de pagamento do pedido'); expect(fixture.nativeElement.textContent).toContain('Data não configurada.');
    const summary = fixture.nativeElement.querySelector('.summary') as HTMLElement;
    expect(summary.textContent).toContain('10,00'); expect(summary.textContent).not.toContain('Custo total'); expect(summary.textContent).not.toContain('Total do CSV');
  });
  it('reports serialization failure without crashing or leaving the copy buttons busy', async () => {
    fixture.componentInstance.data = { ...sampleData(0), rowSource: { length: 100, rowAt: index => { if (index >= 80) throw new Error('cannot prepare'); return ['VER5', '001', 100]; } } };
    fixture.detectChanges(); await component.copy(true);
    expect(component.copying).toBeFalse(); expect(component.fallbackText).toBe(''); expect(component.status).toContain('intervalo menor');
  });
});
