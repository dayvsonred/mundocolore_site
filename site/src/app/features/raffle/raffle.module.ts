import { NgModule } from '@angular/core';
import { CommonModule } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { RouterModule } from '@angular/router';
import { RafflePageComponent } from './raffle-page/raffle-page.component';
@NgModule({ declarations: [RafflePageComponent], imports: [CommonModule, FormsModule, RouterModule.forChild([{ path: ':publicId', component: RafflePageComponent }])] })
export class RaffleModule {}
