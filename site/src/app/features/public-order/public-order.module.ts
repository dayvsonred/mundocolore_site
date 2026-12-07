import { NgModule, Component, OnInit, OnDestroy } from '@angular/core';
import { CommonModule } from '@angular/common';
import { RouterModule, ActivatedRoute } from '@angular/router';
import { HttpClient } from '@angular/common/http';
import { Meta } from '@angular/platform-browser';
import { Subscription, timer, of } from 'rxjs';
import { switchMap, catchError } from 'rxjs/operators';
import { environment } from '../../../environments/environment';

@Component({
  selector: 'app-public-order',
  template: `<main><h1>Mundo Colore</h1><p *ngIf="loading">Carregando pedido…</p><p role="alert" *ngIf="error">Pedido indisponível. Confira o link com a loja.</p>
    <ng-container *ngIf="data"><h2>{{ data.customer_name }}</h2><p>Bairro: {{ data.neighborhood }}</p><h3>{{ data.order_name }}</h3>
    <p>{{ data.checked_count }} de {{ data.total_count }} unidades bipadas</p>
    <ol><li *ngFor="let item of data.items"><strong>{{ item.description }}</strong><p>Roupa: {{ item.code }} · Cor: {{ item.color }} · Tamanho: {{ item.size }}</p>
    <span [class.checked]="item.bipado">{{ item.bipado ? 'Bipado' : 'Não bipado' }}</span><small *ngIf="item.bipado_at"> · {{ item.bipado_at | date:'dd/MM/yyyy HH:mm:ss':'-0300' }}</small></li></ol>
    <p class="reference">Documento: {{ data.document_id }}<br>Verificação: {{ data.verification_id }}</p></ng-container></main>`,
  styles: [`main{max-width:760px;margin:24px auto;padding:24px;background:#fff;color:#263238;font-size:16px}h1{color:#674191}li{padding:16px 8px;border-bottom:1px solid #ddd}li p{margin:8px 0}.checked{color:#256139;font-weight:bold}.reference{overflow-wrap:anywhere;color:#52636c;font-size:14px;margin-top:24px}`]
})
export class PublicOrderComponent implements OnInit, OnDestroy {
  data: any; loading = true; error = false;
  private subscription?: Subscription;
  private previousRobots?: string; private previousReferrer?: string;
  constructor(private route: ActivatedRoute, private http: HttpClient, private meta: Meta) {}
  ngOnInit(): void {
    this.previousRobots = this.meta.getTag('name="robots"')?.content;
    this.previousReferrer = this.meta.getTag('name="referrer"')?.content;
    this.meta.updateTag({ name: 'robots', content: 'noindex,nofollow' });
    this.meta.updateTag({ name: 'referrer', content: 'no-referrer' });
    const token = this.route.snapshot.paramMap.get('token') || '';
    this.subscription = timer(0, 15000).pipe(switchMap(() => this.http.get(`${environment.apiUrl}/public-orders/${encodeURIComponent(token)}`).pipe(catchError(() => of(null)))))
      .subscribe(result => { this.data = result; this.loading = false; this.error = !result; });
  }
  ngOnDestroy(): void {
    this.subscription?.unsubscribe(); this.meta.removeTag('name="robots"'); this.meta.removeTag('name="referrer"');
    if (this.previousRobots) this.meta.addTag({ name: 'robots', content: this.previousRobots });
    if (this.previousReferrer) this.meta.addTag({ name: 'referrer', content: this.previousReferrer });
  }
}
@NgModule({ declarations: [PublicOrderComponent], imports: [CommonModule, RouterModule.forChild([{ path: ':token', component: PublicOrderComponent }])] })
export class PublicOrderModule {}
