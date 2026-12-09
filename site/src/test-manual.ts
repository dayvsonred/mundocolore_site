// Scoped entry point: legacy specs currently fail TypeScript's strict checks.
import 'zone.js/testing';
import { getTestBed } from '@angular/core/testing';
import { BrowserDynamicTestingModule, platformBrowserDynamicTesting } from '@angular/platform-browser-dynamic/testing';

getTestBed().initTestEnvironment(BrowserDynamicTestingModule, platformBrowserDynamicTesting());
import './app/features/account/manual-admin/manual-admin.component.spec';
import './app/features/account/manual-admin/manual-order-export.spec';
import './app/features/account/manual-admin/installment-schedule.spec';
import './app/features/account/manual-admin/manual-item-edit-dialog.component.spec';
import './app/core/services/manual-orders.service.spec';
import './app/features/public-order/public-order.spec';
