import { DOCUMENT } from '@angular/common';
import { Component, HostListener, Inject, OnDestroy, OnInit } from '@angular/core';
import { Router } from '@angular/router';
import { CartService } from '../../../core/services/cart.service';
import { AuthenticationService } from '../../../core/services/auth.service';
import { APP_NAME } from '../../../core/constants/branding';

@Component({
  selector: 'app-navbar',
  templateUrl: './navbar.component.html',
  styleUrls: ['./navbar.component.scss']
})
export class NavbarComponent implements OnInit, OnDestroy {
  readonly logoPath = 'assets/images/logo-mundo-colore.jpg';
  readonly brandName = APP_NAME;

  mobileMenuOpen = false;
  isNavbarSolid = false;
  cartItemCount = 0;

  readonly menuItems = [
    { id: 'collections', label: 'Coleções', route: '/colecoes', icon: 'grid_view' },
    { id: 'promotions', label: 'Promoções', route: '/promocoes', icon: 'local_offer' },
    { id: 'contact', label: 'Contato', route: '/contato', icon: 'chat_bubble_outline' }
  ];

  constructor(
    private router: Router,
    private cartService: CartService,
    private authService: AuthenticationService,
    @Inject(DOCUMENT) private document: Document
  ) { }

  ngOnInit(): void {
    this.cartService.cartItems$.subscribe(items => {
      this.cartItemCount = items.reduce((total, item) => total + item.quantity, 0);
    });
  }

  ngOnDestroy(): void {
    this.unlockPageScroll();
  }

  @HostListener('window:scroll')
  onWindowScroll(): void {
    this.isNavbarSolid = window.scrollY > 24;
  }

  @HostListener('window:resize')
  onWindowResize(): void {
    if (window.innerWidth > 900 && this.mobileMenuOpen) {
      this.closeMobileMenu();
    }
  }

  @HostListener('document:keydown.escape')
  onEscapeKey(): void {
    this.closeMobileMenu();
  }

  toggleMobileMenu(): void {
    this.mobileMenuOpen = !this.mobileMenuOpen;
    this.document.body.classList.toggle('mobile-menu-active', this.mobileMenuOpen);
  }

  closeMobileMenu(): void {
    this.mobileMenuOpen = false;
    this.unlockPageScroll();
  }

  navigateHome(): void {
    this.router.navigate(['/home']);
    this.closeMobileMenu();
  }

  navigateToCatalog(): void {
    this.router.navigate(['/catalog']);
    this.closeMobileMenu();
  }

  navigateToCart(): void {
    this.router.navigate(['/cart']);
    this.closeMobileMenu();
  }

  navigateToMyAccount(): void {
    const route = this.authService.isAuthenticated() ? '/minha-conta' : '/auth/login';
    this.router.navigate([route]);
    this.closeMobileMenu();
  }

  navigateToMenuItem(route: string): void {
    this.router.navigate([route]);
    this.closeMobileMenu();
  }

  private unlockPageScroll(): void {
    this.document.body.classList.remove('mobile-menu-active');
  }
}
