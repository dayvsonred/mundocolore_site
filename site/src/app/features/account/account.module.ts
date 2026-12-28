import { NgModule } from '@angular/core';
import { CommonModule } from '@angular/common';

import { AccountRoutingModule } from './account-routing.module';
import { AccountPageComponent } from './account-page/account-page.component';
import { ChangePasswordComponent } from './change-password/change-password.component';
import { ProfileDetailsComponent } from './profile-details/profile-details.component';
import { SharedModule } from 'src/app/shared/shared.module';
import { ProfileDataComponent } from './profile-data/profile-data.component';
import { ProfileDataPixComponent } from './profile-data-pix/profile-data-pix.component';
import { ProfileChangeNameComponent } from './profile-change-name/profile-change-name.component';
import { BrandRegistrationComponent } from './brand-registration/brand-registration.component';
import { CollectionRegistrationComponent } from './collection-registration/collection-registration.component';
import { ProductListComponent } from './product-list/product-list.component';
import { ProductRegistrationComponent } from './product-registration/product-registration.component';
import { AdminUsersComponent } from './admin-users/admin-users.component';
import { AdminOrdersComponent } from './admin-orders/admin-orders.component';
import { AdminOrderPaymentsComponent } from './admin-order-payments/admin-order-payments.component';
import { AdminAnalyticsComponent } from './admin-analytics/admin-analytics.component';
import { AdminEmailsComponent } from './admin-emails/admin-emails.component';
import { ManualAdminComponent } from './manual-admin/manual-admin.component';
import { ManualBillingComponent } from './manual-billing/manual-billing.component';
import { CustomerMergeDialogComponent } from './manual-admin/customer-merge-dialog.component';
import { ManualItemCreateDialogComponent } from './manual-admin/manual-item-create-dialog.component';
import { ManualItemEditDialogComponent } from './manual-admin/manual-item-edit-dialog.component';
import { PrintingAdminComponent } from './printing-admin/printing-admin.component';
import { ExternalRegistrationsComponent } from './external-registrations/external-registrations.component';
import { ExternalRegistrationLinkDialogComponent } from './external-registrations/external-registration-link-dialog.component';
import { ManualConferencesComponent } from './manual-conferences/manual-conferences.component';

@NgModule({
  imports: [
    CommonModule,
    SharedModule,
    AccountRoutingModule
  ],
  declarations: [
    ManualConferencesComponent,
    ExternalRegistrationsComponent,
    ExternalRegistrationLinkDialogComponent,
    AccountPageComponent,
    ChangePasswordComponent,
    ProfileDetailsComponent,
    ProfileDataComponent,
    ProfileDataPixComponent,
    ProfileChangeNameComponent,
    BrandRegistrationComponent,
    CollectionRegistrationComponent,
    ProductListComponent,
    ProductRegistrationComponent,
    AdminUsersComponent,
    AdminOrdersComponent,
    AdminOrderPaymentsComponent,
    AdminAnalyticsComponent,
    AdminEmailsComponent,
    ManualAdminComponent,
    ManualBillingComponent,
    CustomerMergeDialogComponent,
    ManualItemCreateDialogComponent,
    ManualItemEditDialogComponent,
    PrintingAdminComponent
  ],
  exports: [AccountPageComponent]
})
export class AccountModule { }
