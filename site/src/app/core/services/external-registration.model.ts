import { AbstractControl, ValidationErrors, ValidatorFn } from '@angular/forms';

export const EXTERNAL_FIELDS = [
  { key: 'name', label: 'Nome', autocomplete: 'name' },
  { key: 'phone', label: 'Telefone / WhatsApp', autocomplete: 'tel' },
  { key: 'email', label: 'E-mail', autocomplete: 'email' },
  { key: 'cpf', label: 'CPF', autocomplete: 'off' },
  { key: 'postal_code', label: 'CEP', autocomplete: 'postal-code' },
  { key: 'street', label: 'Logradouro', autocomplete: 'address-line1' },
  { key: 'number', label: 'Número', autocomplete: 'off' },
  { key: 'complement', label: 'Complemento', autocomplete: 'address-line2' },
  { key: 'neighborhood', label: 'Bairro', autocomplete: 'address-level3' },
  { key: 'city', label: 'Cidade', autocomplete: 'address-level2' },
  { key: 'state', label: 'UF', autocomplete: 'address-level1' },
  { key: 'referral_name', label: 'Indicação', autocomplete: 'off' }
] as const;
export type ExternalField = typeof EXTERNAL_FIELDS[number]['key'];
export type ExternalContact = Record<ExternalField, string>;
export interface ExternalRegistration extends ExternalContact {
  id: string; created_at: string; revision: number; status: 'pending' | 'linked';
  client_id?: string; linked_customer_name?: string; linked_by?: string; linked_at?: string; linked_fields?: ExternalField[];
}
export interface ExternalRegistrationPage { items: ExternalRegistration[]; next_cursor: string; }
export const BRAZIL_STATES = 'AC AL AP AM BA CE DF ES GO MA MT MS MG PA PB PR PE PI RJ RN RS RO RR SC SP SE TO'.split(' ');
export function validExternalCPF(value: string): boolean {
  if (!/^\d{11}$/.test(value) || /^(\d)\1{10}$/.test(value)) return false;
  for (let end = 9; end <= 10; end++) {
    let sum = 0;
    for (let i = 0; i < end; i++) sum += Number(value[i]) * (end + 1 - i);
    const digit = (sum * 10) % 11;
    if ((digit === 10 ? 0 : digit) !== Number(value[end])) return false;
  }
  return true;
}
export function externalFieldValidator(field: ExternalField): ValidatorFn {
  return (control: AbstractControl): ValidationErrors | null => {
    const value = String(control.value ?? '').trim(), digits = value.replace(/\D/g, '');
    if (!value) return field === 'name' || field === 'phone' ? { required: true } : null;
    if (value.length > 200 || /[\x00-\x1f\x7f]/.test(value)) return { invalid: true };
    if (['phone', 'cpf', 'postal_code'].includes(field) && !/^[0-9 ()./+\-]*$/.test(value)) return { invalid: true };
    if (field === 'phone' && (digits.length < 10 || digits.length > 15)) return { invalid: true };
    if (field === 'cpf' && !validExternalCPF(digits)) return { invalid: true };
    if (field === 'postal_code' && digits.length !== 8) return { invalid: true };
    if (field === 'email' && !/^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(value)) return { invalid: true };
    if (field === 'state' && !BRAZIL_STATES.includes(value.toUpperCase())) return { invalid: true };
    return null;
  };
}
