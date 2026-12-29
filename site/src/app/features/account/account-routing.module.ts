import { NgModule } from '@angular/core';
import { Routes, RouterModule } from '@angular/router';
import { UserLayoutComponent } from 'src/app/shared/layouts/user-layout/user-layout.component';
import { AdminGuard } from 'src/app/core/guards/admin.guard';

import { AccountPageComponent } from './account-page/account-page.component';
import { BrandRegistrationComponent } from './brand-registration/brand-registration.component';
import { CollectionRegistrationComponent } from './collection-registration/collection-registration.component';
import { ProductListComponent } from './product-list/product-list.component';
import { ProductRegistrationComponent } from './product-registration/product-registration.component';
import { AdminUsersComponent } from './admin-users/admin-users.component';
import { AdminOrdersComponent } from './admin-orders/admin-orders.component';
import { AdminOrderPaymentsComponent } from './admin-order-payments/admin-order-payments.component';
import { ChangePasswordComponent } from './change-password/change-password.component';
import { AdminAnalyticsComponent } from './admin-analytics/admin-analytics.component';
import { AdminEmailsComponent } from './admin-emails/admin-emails.component';
import { ManualAdminComponent } from './manual-admin/manual-admin.component';
import { ManualBillingComponent } from './manual-billing/manual-billing.component';
import { PrintingAdminComponent } from './printing-admin/printing-admin.component';
import { ExternalRegistrationsComponent } from './external-registrations/external-registrations.component';
import { ManualConferencesComponent, ManualConferencesLeaveGuard } from './manual-conferences/manual-conferences.component';

const routes: Routes = [
  {
    path: '',
    component: UserLayoutComponent,
    children: [
      { path: 'sorteios', loadChildren: () => import('./raffle-admin/raffle-admin.module').then(m => m.RaffleAdminModule), canActivate: [AdminGuard] },
      { path: 'preenchimento-externo', component: ExternalRegistrationsComponent, canActivate: [AdminGuard] },
      { path: '', component: AccountPageComponent },
      { path: 'meus-pedidos', loadChildren: () => import('./orders/orders.module').then(m => m.OrdersModule) },
      { path: 'meus-dados', loadChildren: () => import('./profile/profile.module').then(m => m.ProfileModule) },
      { path: 'meus-enderecos', loadChildren: () => import('./addresses/addresses.module').then(m => m.AddressesModule) },
      { path: 'meus-cartoes', loadChildren: () => import('./cards/cards.module').then(m => m.CardsModule) },
      { path: 'alterar-senha', component: ChangePasswordComponent },
      { path: 'cadastro-marcas', component: BrandRegistrationComponent, canActivate: [AdminGuard] },
      { path: 'cadastro-colecoes', component: CollectionRegistrationComponent, canActivate: [AdminGuard] },
      { path: 'cadastro-produtos', component: ProductRegistrationComponent, canActivate: [AdminGuard] },
      { path: 'cadastro-produtos/:brand', component: ProductRegistrationComponent, canActivate: [AdminGuard] },
      { path: 'lista-produtos', component: ProductListComponent, canActivate: [AdminGuard] },
      { path: 'lista-usuarios', component: AdminUsersComponent, canActivate: [AdminGuard] },
      { path: 'lista-pedidos', component: AdminOrdersComponent, canActivate: [AdminGuard] },
      { path: 'pedidos-manuais', component: ManualAdminComponent, canActivate: [AdminGuard], data: { view: 'orders-manual' } },
      { path: 'cobranca-manual', component: ManualBillingComponent, canActivate: [AdminGuard] },
      { path: 'verificacoes-impressoes', component: PrintingAdminComponent, canActivate: [AdminGuard] },
      { path: 'clientes-manuais', component: ManualAdminComponent, canActivate: [AdminGuard], data: { view: 'customers-manual' } },
      { path: 'notas-danfe', component: ManualAdminComponent, canActivate: [AdminGuard], data: { view: 'danfe' } },
      { path: 'conferencias-manual', component: ManualConferencesComponent, canActivate: [AdminGuard], canDeactivate: [ManualConferencesLeaveGuard] },
      { path: 'pedidos-pagamentos', component: AdminOrderPaymentsComponent, canActivate: [AdminGuard] },
      { path: 'analytics-acessos', component: AdminAnalyticsComponent, canActivate: [AdminGuard] },
      { path: 'emails', component: AdminEmailsComponent, canActivate: [AdminGuard] },
    ]
  }
];

@NgModule({
  imports: [RouterModule.forChild(routes)],
  exports: [RouterModule]
})
export class AccountRoutingModule { }
