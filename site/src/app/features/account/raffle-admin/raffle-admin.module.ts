import { NgModule } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule, ReactiveFormsModule } from '@angular/forms';
import { RouterModule } from '@angular/router';
import { RaffleAdminComponent } from './raffle-admin.component';
@NgModule({ declarations: [RaffleAdminComponent], imports: [CommonModule, FormsModule, ReactiveFormsModule, RouterModule.forChild([{ path: '', component: RaffleAdminComponent }, { path: ':eventId', component: RaffleAdminComponent }])] })
export class RaffleAdminModule {}
