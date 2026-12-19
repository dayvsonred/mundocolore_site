import { NgModule } from '@angular/core';
import { CommonModule } from '@angular/common';
import { RouterModule } from '@angular/router';
import { NgxMaskModule } from 'ngx-mask';
import { SharedModule } from '../../shared/shared.module';
import { ExternalRegistrationComponent } from './external-registration.component';

@NgModule({ declarations: [ExternalRegistrationComponent], imports: [CommonModule, SharedModule, NgxMaskModule, RouterModule.forChild([{ path: '', component: ExternalRegistrationComponent }])] })
export class ExternalRegistrationModule {}
