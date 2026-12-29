import { Component, Input, OnInit } from '@angular/core';
import { Router } from '@angular/router';
import { AuthenticationService } from 'src/app/core/services/auth.service';

interface MenuItem {
  label: string;
  route: string;
  icon: string;
  active?: boolean;
}

@Component({
  selector: 'app-user-sidebar',
  templateUrl: './user-sidebar.component.html',
  styleUrls: ['./user-sidebar.component.scss']
})
export class UserSidebarComponent implements OnInit {
  @Input() activeRoute: string = '';
  isAdmin = false;
  mobileMenuOpen = false;

  private readonly adminMenuItems: MenuItem[] = [
    { label: 'Sorteio gerenciar', route: '/minha-conta/sorteios', icon: 'celebration' },
    { label: 'Lista usuarios', route: '/minha-conta/lista-usuarios', icon: 'people' },
    { label: 'Pedidos', route: '/minha-conta/lista-pedidos', icon: 'receipt_long' },
    { label: 'Pedidos manuais', route: '/minha-conta/pedidos-manuais', icon: 'playlist_add' },
    { label: 'Cobranca Manual', route: '/minha-conta/cobranca-manual', icon: 'request_quote' },
    { label: 'Verificações e impressões', route: '/minha-conta/verificacoes-impressoes', icon: 'fact_check' },
    { label: 'Clientes manuais', route: '/minha-conta/clientes-manuais', icon: 'contacts' },
    { label: 'Preenchimento externo', route: '/minha-conta/preenchimento-externo', icon: 'assignment_ind' },
    { label: 'Notas DANFE', route: '/minha-conta/notas-danfe', icon: 'description' },
    { label: 'Conferencias Manual', route: '/minha-conta/conferencias-manual', icon: 'calculate' },
    { label: 'Pedidos pagamentos', route: '/minha-conta/pedidos-pagamentos', icon: 'payments' },
    { label: 'Acessos por dia', route: '/minha-conta/analytics-acessos', icon: 'analytics' },
    { label: 'E-mails', route: '/minha-conta/emails', icon: 'mail' },
    {
      label: 'Cadastro de marcas',
      route: '/minha-conta/cadastro-marcas',
      icon: 'sell'
    },
    {
      label: 'Cadastro de colecoes',
      route: '/minha-conta/cadastro-colecoes',
      icon: 'collections_bookmark'
    },
    {
      label: 'Cadastro de produtos',
      route: '/minha-conta/cadastro-produtos',
      icon: 'inventory_2'
    },
    {
      label: 'Lista Produtos',
      route: '/minha-conta/lista-produtos',
      icon: 'manage_search'
    }
  ];

  private readonly baseMenuItems: MenuItem[] = [
    { label: 'Minha Conta', route: '/minha-conta', icon: 'account_circle' },
    { label: 'Meus Pedidos', route: '/minha-conta/meus-pedidos', icon: 'shopping_bag' },
    { label: 'Meus Dados', route: '/minha-conta/meus-dados', icon: 'person' },
    { label: 'Meus Endereços', route: '/minha-conta/meus-enderecos', icon: 'location_on' },
    { label: 'Meus Cartões', route: '/minha-conta/meus-cartoes', icon: 'credit_card' },
    { label: 'Comprar Novamente', route: '/minha-conta/comprar-novamente', icon: 'refresh' },
    { label: 'Meus Favoritos', route: '/minha-conta/favoritos', icon: 'favorite' },
    { label: 'Minhas Avaliações', route: '/minha-conta/avaliacoes', icon: 'star' },
    { label: 'Minhas Notificações', route: '/minha-conta/notificacoes', icon: 'notifications' },
    { label: 'Suporte', route: '/minha-conta/suporte', icon: 'help' }
  ];

  constructor(private router: Router, private authService: AuthenticationService) {}

  ngOnInit(): void {
    this.isAdmin = !!this.authService.getCurrentUser()?.isAdmin;
    this.authService.refreshAdminStatus().subscribe((isAdmin) => {
      this.isAdmin = isAdmin;
    });
  }

  get menuItems(): MenuItem[] {
    if (!this.isAdmin) {
      return this.baseMenuItems;
    }

    return [...this.baseMenuItems, ...this.adminMenuItems];
  }

  get activeMenuItem(): MenuItem {
    return this.menuItems.find((item) => this.isActive(item.route)) || this.baseMenuItems[0];
  }

  toggleMobileMenu(): void {
    this.mobileMenuOpen = !this.mobileMenuOpen;
  }

  isActive(route: string): boolean {
    if (route === '/minha-conta') {
      return this.activeRoute === route;
    }

    return this.activeRoute === route || this.activeRoute.startsWith(`${route}/`);
  }

  navigateTo(route: string): void {
    this.mobileMenuOpen = false;
    this.router.navigate([route]);
  }

  logout(): void {
    this.authService.logout();
    this.router.navigate(['/auth/login']);
  }
}
