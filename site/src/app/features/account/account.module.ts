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
import { ManualItemEditDialogComponent } from './manual-admin/manual-item-edit-dialog.component';
import { PrintingAdminComponent } from './printing-admin/printing-admin.component';

@NgModule({
  imports: [
    CommonModule,
    SharedModule,
    AccountRoutingModule
  ],
  declarations: [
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
    ManualItemEditDialogComponent,
    PrintingAdminComponent
  ],
  exports: [AccountPageComponent]
})
export class AccountModule { }
