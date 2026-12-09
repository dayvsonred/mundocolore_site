import { displayDueDate, documentInstallments, installmentLines, previewDueDates } from './installment-schedule';
import { ManualOrderDocument } from '../../../core/services/manual-orders.service';

describe('Installment dates', () => {
  it('previews 30-day intervals, fixed dates and the original day after February', () => {
    expect(previewDueDates('2026-11-10',false)).toEqual(['2026-11-10','2026-12-10','2027-01-09']);
    expect(previewDueDates('2026-11-20',true)).toEqual(['2026-11-20','2026-12-20','2027-01-20']);
    expect(previewDueDates('2027-01-31',true)).toEqual(['2027-01-31','2027-02-28','2027-03-31']);
    expect(previewDueDates('2028-01-31',true)).toEqual(['2028-01-31','2028-02-29','2028-03-31']);
    expect(previewDueDates('2026-02-30',false)).toEqual([]); expect(previewDueDates('',false)).toEqual([]);
    expect(displayDueDate('2026-11-10')).toBe('10/11/2026');
  });
  it('uses API dates and integer cent amounts and retains legacy undated lines', () => {
    const doc = { installments:3,total_sale_price_cents:79300,installment_schedule:[
      {number:1,amount_cents:26434,due_date:'2026-11-10'},
      {number:2,amount_cents:26433,due_date:'2026-12-10'},
      {number:3,amount_cents:26433,due_date:'2027-01-09'}
    ] } as ManualOrderDocument;
    expect(installmentLines(doc)[1]).toBe('2ª R$ 264,33  - 10/12/2026');
    expect(documentInstallments(doc).reduce((sum,row)=>sum+row.amount_cents,0)).toBe(79300);
    delete doc.installment_schedule;
    expect(installmentLines(doc)[0]).toContain('1X R$'); expect(installmentLines(doc)[0]).not.toContain(' - ');
  });
});
