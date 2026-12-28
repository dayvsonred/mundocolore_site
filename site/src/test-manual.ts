// Scoped entry point: legacy specs currently fail TypeScript's strict checks.
import 'zone.js/testing';
import { getTestBed } from '@angular/core/testing';
import { registerLocaleData } from '@angular/common';
import localePt from '@angular/common/locales/pt';
import { BrowserDynamicTestingModule, platformBrowserDynamicTesting } from '@angular/platform-browser-dynamic/testing';

registerLocaleData(localePt, 'pt-BR');
getTestBed().initTestEnvironment(BrowserDynamicTestingModule, platformBrowserDynamicTesting());
import './app/features/account/manual-admin/manual-admin.component.spec';
import './app/features/account/manual-admin/manual-order-export.spec';
import './app/features/account/manual-admin/installment-schedule.spec';
import './app/features/account/manual-admin/manual-item-edit-dialog.component.spec';
import './app/features/account/manual-admin/customer-operations-dialog.spec';
import './app/core/services/manual-orders.service.spec';
import './app/core/services/manual-order-export-data.service.spec';
import './app/core/services/manual-order-complete.service.spec';
import './app/core/services/manual-billing.service.spec';
import './app/features/account/manual-admin/manual-complete-order-export.spec';
import './app/features/account/manual-billing/manual-billing.component.spec';
import './app/features/account/manual-admin/manual-web-spreadsheet.spec';
import './app/features/account/manual-admin/manual-payment-web-spreadsheet.spec';
import './app/shared/components/web-spreadsheet/web-spreadsheet.component.spec';
import './app/features/public-order/public-order.spec';
import './app/features/external-registration/external-registration.spec';
import './app/features/account/external-registrations/external-registrations.spec';
import './app/core/services/external-registrations.service.spec';
import './app/features/account/manual-conferences/manual-conferences.component.spec';
import './app/core/services/manual-conferences.service.spec';
