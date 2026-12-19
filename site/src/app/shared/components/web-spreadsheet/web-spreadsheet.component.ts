import { ChangeDetectionStrategy, ChangeDetectorRef, Component, ElementRef, EventEmitter, Input, NgZone, OnChanges, OnDestroy, Output, ViewChild } from '@angular/core';
import { CellRange, spreadsheetCellText, spreadsheetClipboard, spreadsheetRow, spreadsheetRowCount, SpreadsheetMetric, WebSpreadsheetData } from './web-spreadsheet.model';

type GridPoint = { row: number; column: number };

@Component({
  selector: 'app-web-spreadsheet',
  templateUrl: './web-spreadsheet.component.html',
  styleUrls: ['./web-spreadsheet.component.scss'],
  changeDetection: ChangeDetectionStrategy.OnPush
})
export class WebSpreadsheetComponent implements OnChanges, OnDestroy {
  @Input() data!: WebSpreadsheetData;
  @Output() closed = new EventEmitter<void>();
  @ViewChild('viewport', { static: true }) viewport!: ElementRef<HTMLDivElement>;
  @ViewChild('manualCopy') manualCopy?: ElementRef<HTMLTextAreaElement>;
  readonly rowHeight = 28;
  readonly headerHeight = 56;
  readonly letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ';
  includeHeaders = true;
  selection?: CellRange;
  widths: number[] = [];
  visibleRows: { index: number; cells: string[] }[] = [];
  topSpace = 0;
  bottomSpace = 0;
  status = '';
  fallbackText = '';
  copying = false;
  private anchor?: GridPoint;
  private active?: GridPoint;
  private dragging = false;
  private resizing?: { column: number; x: number; width: number };
  private pointer?: { x: number; y: number };
  private scrollFrame = 0;
  private generation = 0;
  private destroyed = false;

  constructor(private changeDetector: ChangeDetectorRef, private zone: NgZone) {}

  ngOnChanges(): void {
    this.generation++;
    this.stopDrag();
    this.widths = this.data.columns.map(column => column.width);
    this.selection = undefined; this.anchor = undefined; this.active = undefined;
    this.status = ''; this.fallbackText = ''; this.copying = false;
    this.viewport.nativeElement.scrollTop = 0;
    this.viewport.nativeElement.scrollLeft = 0;
    this.updateVisibleRows();
  }
  get tableWidth(): number { return 44 + this.widths.reduce((total, width) => total + width, 0); }
  get totalRows(): number { return spreadsheetRowCount(this.data); }
  get title(): string { return this.data.title || 'Planilha de exportação do pedido'; }
  get summaryItems(): SpreadsheetMetric[] {
    return this.data.summaryItems || [
      { label: 'Itens exportados', value: this.data.summary.count, kind: 'count' },
      { label: 'Custo total', value: this.data.summary.costCents, kind: 'money' },
      { label: 'Total do CSV', value: this.data.summary.csvCents, kind: 'money' },
      { label: 'Valor total de venda', value: this.data.summary.saleCents, kind: 'money', positive: true },
      { label: 'Modalidade', value: this.data.summary.scope, kind: 'text' }
    ];
  }
  get viewportHeight(): number { return Math.min(420, Math.max(180, this.headerHeight + this.totalRows * this.rowHeight + 16)); }
  get allRange(): CellRange { return { top: 0, bottom: this.totalRows - 1, left: 0, right: this.data.columns.length - 1 }; }
  trackRow(_index: number, row: { index: number }): number { return row.index; }
  updateVisibleRows(): void {
    const viewport = this.viewport.nativeElement;
    const start = Math.max(0, Math.floor((viewport.scrollTop - this.headerHeight) / this.rowHeight) - 8);
    const end = Math.min(this.totalRows, start + Math.ceil((viewport.clientHeight || 420) / this.rowHeight) + 20);
    this.topSpace = start * this.rowHeight;
    this.bottomSpace = Math.max(0, (this.totalRows - end) * this.rowHeight);
    this.visibleRows = Array.from({ length: Math.max(0, end - start) }, (_, offset) => {
      const row = spreadsheetRow(this.data, start + offset);
      return { index: start + offset, cells: this.data.columns.map((column, index) => spreadsheetCellText(row[index] ?? '', column)) };
    });
  }
  selected(row: number, column: number): boolean {
    const range = this.selection;
    return !!range && row >= range.top && row <= range.bottom && column >= range.left && column <= range.right;
  }
  rowSelected(row: number): boolean {
    return !!this.selection && this.selection.left === 0 && this.selection.right === this.data.columns.length - 1 &&
      row >= this.selection.top && row <= this.selection.bottom;
  }
  columnSelected(column: number): boolean {
    return !!this.selection && this.selection.top === 0 && this.selection.bottom === this.totalRows - 1 &&
      column >= this.selection.left && column <= this.selection.right;
  }
  private pointAt(x: number, y: number): GridPoint | undefined {
    const element = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-row][data-column]');
    if (!element || !this.viewport.nativeElement.contains(element)) return undefined;
    return { row: Number(element.dataset['row']), column: Number(element.dataset['column']) };
  }
  pointerDown(event: PointerEvent): void {
    if (event.button !== 0 || !this.totalRows || (event.target as HTMLElement).closest('.resize-handle')) return;
    const point = this.pointAt(event.clientX, event.clientY);
    if (!point) return;
    event.preventDefault();
    this.viewport.nativeElement.focus({ preventScroll: true });
    if (!event.shiftKey || !this.anchor || (this.anchor.row < 0) !== (point.row < 0) || (this.anchor.column < 0) !== (point.column < 0)) this.anchor = point;
    this.selectTo(point);
    this.dragging = true;
    this.pointer = { x: event.clientX, y: event.clientY };
    this.viewport.nativeElement.setPointerCapture(event.pointerId);
    this.zone.runOutsideAngular(() => { this.scrollFrame = requestAnimationFrame(() => this.autoScroll()); });
  }
  pointerMove(event: PointerEvent): void {
    if (this.resizing) {
      const resize = this.resizing;
      this.widths = this.widths.map((width, index) => index === resize.column ? Math.max(72, Math.min(600, resize.width + event.clientX - resize.x)) : width);
      return;
    }
    if (!this.dragging) return;
    this.pointer = { x: event.clientX, y: event.clientY };
    const point = this.pointAt(event.clientX, event.clientY);
    if (point) this.selectTo(point);
  }
  pointerUp(event: PointerEvent): void {
    this.stopDrag();
    if (this.viewport.nativeElement.hasPointerCapture(event.pointerId)) this.viewport.nativeElement.releasePointerCapture(event.pointerId);
  }
  private stopDrag(): void {
    this.dragging = false; this.resizing = undefined; this.pointer = undefined;
    cancelAnimationFrame(this.scrollFrame);
  }
  private selectTo(point: GridPoint): void {
    if (!this.anchor) return;
    const anchor = this.anchor;
    this.active = point;
    this.selection = {
      top: anchor.row < 0 ? 0 : Math.min(anchor.row, Math.max(0, point.row)),
      bottom: anchor.row < 0 ? this.totalRows - 1 : Math.max(anchor.row, point.row),
      left: anchor.column < 0 ? 0 : Math.min(anchor.column, Math.max(0, point.column)),
      right: anchor.column < 0 ? this.data.columns.length - 1 : Math.max(anchor.column, point.column)
    };
  }
  private autoScroll(): void {
    if (!this.dragging || !this.pointer) return;
    const viewport = this.viewport.nativeElement, rect = viewport.getBoundingClientRect(), pointer = this.pointer;
    const dy = pointer.y > rect.bottom - 24 ? 18 : pointer.y < rect.top + this.headerHeight + 16 ? -18 : 0;
    const dx = pointer.x > rect.right - 24 ? 18 : pointer.x < rect.left + 60 ? -18 : 0;
    if (dy || dx) {
      const oldTop = viewport.scrollTop, oldLeft = viewport.scrollLeft;
      viewport.scrollTop += dy; viewport.scrollLeft += dx;
      if (oldTop !== viewport.scrollTop || oldLeft !== viewport.scrollLeft) this.zone.run(() => {
        this.updateVisibleRows();
        const point = this.pointAt(Math.max(rect.left + 45, Math.min(pointer.x, rect.right - 20)), Math.max(rect.top + this.headerHeight + 1, Math.min(pointer.y, rect.bottom - 20)));
        if (point) this.selectTo(point);
        this.changeDetector.markForCheck();
      });
    }
    this.scrollFrame = requestAnimationFrame(() => this.autoScroll());
  }
  resizeColumn(event: PointerEvent, column: number): void {
    if (event.button !== 0) return;
    event.preventDefault(); event.stopPropagation();
    this.resizing = { column, x: event.clientX, width: this.widths[column] };
    this.viewport.nativeElement.setPointerCapture(event.pointerId);
  }
  resizeByKeyboard(event: KeyboardEvent, column: number): void {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    event.preventDefault(); event.stopPropagation();
    this.widths = this.widths.map((width, index) => index === column ? Math.max(72, Math.min(600, width + (event.key === 'ArrowRight' ? 16 : -16))) : width);
  }
  keyDown(event: KeyboardEvent): void {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'a') {
      event.preventDefault(); this.selection = this.allRange; this.anchor = { row: 0, column: 0 }; return;
    }
    if (event.key === 'Escape') { this.selection = undefined; this.anchor = undefined; this.active = undefined; return; }
    const steps: Record<string, [number, number]> = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1] };
    if (!steps[event.key] || !this.totalRows) return;
    event.preventDefault();
    const [dr, dc] = steps[event.key];
    const point = this.selection ? {
      row: Math.max(0, Math.min(this.totalRows - 1, (this.active?.row ?? this.selection.bottom) + dr)),
      column: Math.max(0, Math.min(this.data.columns.length - 1, (this.active?.column ?? this.selection.right) + dc))
    } : { row: 0, column: 0 };
    if (!event.shiftKey || !this.anchor) this.anchor = point;
    this.selectTo(point);
    const viewport = this.viewport.nativeElement;
    const top = point.row * this.rowHeight;
    if (top < viewport.scrollTop) viewport.scrollTop = top;
    if (top + this.rowHeight + this.headerHeight > viewport.scrollTop + viewport.clientHeight) viewport.scrollTop = top + this.rowHeight + this.headerHeight - viewport.clientHeight;
    const left = this.widths.slice(0, point.column).reduce((total, width) => total + width, 0);
    if (left < viewport.scrollLeft) viewport.scrollLeft = left;
    if (left + this.widths[point.column] + 44 > viewport.scrollLeft + viewport.clientWidth) viewport.scrollLeft = left + this.widths[point.column] + 44 - viewport.clientWidth;
    this.updateVisibleRows();
  }
  onCopy(event: ClipboardEvent): void {
    if (!this.selection || !this.totalRows) return;
    if (!event.clipboardData) { event.preventDefault(); void this.copy(false); return; }
    event.preventDefault();
    try {
      const content = spreadsheetClipboard(this.data, this.selection, this.includeHeaders);
      event.clipboardData.setData('text/plain', content.tsv);
      event.clipboardData.setData('text/html', content.html);
      this.status = 'Seleção copiada.';
    } catch { this.status = 'Não foi possível preparar a cópia. Selecione um intervalo menor e tente novamente.'; }
  }
  async copy(all: boolean): Promise<void> {
    if (this.copying || !this.totalRows || (!all && !this.selection)) return;
    const generation = this.generation;
    let content: { tsv: string; html: string } | undefined;
    this.copying = true; this.fallbackText = ''; this.status = '';
    try {
      content = spreadsheetClipboard(this.data, all ? this.allRange : this.selection!, this.includeHeaders);
      if (!navigator.clipboard) throw new Error('Clipboard indisponível');
      if (typeof ClipboardItem !== 'undefined' && navigator.clipboard.write) {
        try {
          await navigator.clipboard.write([new ClipboardItem({ 'text/plain': new Blob([content.tsv], { type: 'text/plain' }), 'text/html': new Blob([content.html], { type: 'text/html' }) })]);
        } catch {
          await navigator.clipboard.writeText(content.tsv);
        }
      } else await navigator.clipboard.writeText(content.tsv);
      if (!this.destroyed && generation === this.generation) this.status = all ? 'Todos os dados copiados.' : 'Seleção copiada.';
    } catch {
      if (!this.destroyed && generation === this.generation) {
        this.fallbackText = content?.tsv || '';
        this.status = content ? 'A cópia automática não está disponível. Copie o texto selecionado abaixo com Ctrl + C.' : 'Não foi possível preparar a cópia. Selecione um intervalo menor e tente novamente.';
      }
    } finally {
      if (!this.destroyed && generation === this.generation) {
        this.copying = false; this.changeDetector.detectChanges();
        if (this.fallbackText) { this.manualCopy?.nativeElement.focus(); this.manualCopy?.nativeElement.select(); }
      }
    }
  }
  ngOnDestroy(): void { this.destroyed = true; this.stopDrag(); }
}
