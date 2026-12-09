from copy import deepcopy
from datetime import date, datetime
from uuid import UUID
from src.domain.exceptions import ValidationError


class OnlineDocument:
    is_online = True

    def __init__(self, data):
        self.data = deepcopy(data)
        if self.data.get('neighborhood') is None: self.data['neighborhood'] = ''
        if self.data.get('installments') in (None, ''): self.data['installments'] = 3

    @property
    def uuid(self): return self.data['verification_id'] if self.data['kind'] == 'label' else self.data['document_id']
    @property
    def created_at(self): return self.data.get('printed_at') or self.data['created_at']
    @property
    def display_date(self): return datetime.fromisoformat(self.created_at.replace('Z', '+00:00')).astimezone().strftime('%d/%m/%Y %H:%M:%S')
    @property
    def qr_text(self): return self.data['qr_content']
    @property
    def barcode(self): return self.data['barcode']
    @property
    def barcode_type(self):
        from src.domain.entities.label import ean13_check_digit
        code = self.barcode
        return 'EAN13' if len(code) == 13 and code.isascii() and code.isdigit() and ean13_check_digit(code[:12]) == code[-1] else 'CODE128'

    def validate(self):
        errors = {}
        if type(self.data.get('installments')) is not int or not 1 <= self.data['installments'] <= 360:
            errors['installments'] = 'Parcelamento deve ser um inteiro entre 1 e 360.'
        for key in ('customer_name', 'neighborhood', 'order_name', 'qr_content'):
            value = self.data.get(key)
            if not isinstance(value, str) or (key != 'neighborhood' and not value.strip()) or len(value) > 2000 or any(ord(c) < 32 for c in value): errors[key] = 'Dados incompletos ou inválidos. Confira o cadastro no Mundo Colore.'
        if not self.qr_text.startswith('https://') or len(self.qr_text.encode()) > 500: errors['qr_content'] = 'Link público inválido.'
        if not self.barcode.isascii() or not self.barcode.isdigit() or len(self.barcode) not in (8, 12, 13, 14): errors['barcode'] = 'Código de barras inválido.'
        try:
            if UUID(self.uuid).version != 4: raise ValueError()
            datetime.fromisoformat(self.created_at.replace('Z', '+00:00'))
        except (ValueError, TypeError): errors['uuid'] = 'Identificação ou data inválida.'
        if self.data.get('kind') not in ('label', 'order'): errors['kind'] = 'Tipo de documento inválido.'
        if self.data.get('kind') == 'order':
            items = self.data.get('items')
            if not isinstance(items, list) or not items:
                errors['items'] = 'Pedido sem itens para imprimir.'
            else:
                total = 0
                for item in items:
                    value = item.get('sale_price_cents') if isinstance(item, dict) else None
                    if type(value) is not int or value < 0:
                        errors['sale_price_cents'] = 'Valor de venda indisponível ou inválido. Busque o pedido novamente no Mundo Colore.'
                        continue
                    total += value
                    code = item.get('barcode') or ''
                    if not isinstance(code, str) or (code and (not code.isascii() or not code.isdigit() or len(code) not in (8, 12, 13, 14))):
                        errors['item_barcode'] = 'Código de barras de um item inválido. Busque o pedido novamente.'
                provided_total = self.data.get('total_sale_price_cents')
                if provided_total is not None and (type(provided_total) is not int or provided_total != total):
                    errors['total_sale_price_cents'] = 'Total do pedido divergente. Busque o pedido novamente no Mundo Colore.'
                schedule = self.data.get('installment_schedule')
                if schedule is not None:
                    count = self.data.get('installments', 3)
                    if not isinstance(schedule, list) or len(schedule) != count:
                        errors['installment_schedule'] = 'Cronograma de parcelas inválido. Atualize os valores do pedido.'
                    else:
                        for index, payment in enumerate(schedule):
                            if not isinstance(payment, dict):
                                errors['installment_schedule'] = 'Parcela inválida.'; continue
                            amount = payment.get('amount_cents'); due = payment.get('due_date', '')
                            expected = total // count + (index < total % count) if type(count) is int and count > 0 else -1
                            if type(amount) is not int or amount != expected or type(payment.get('number')) is not int or payment['number'] != index + 1:
                                errors['installment_schedule'] = 'Valores das parcelas divergentes. Atualize os valores do pedido.'
                            try:
                                if not isinstance(due, str): raise ValueError()
                                if due and (not isinstance(due, str) or len(due) != 10 or date.fromisoformat(due).isoformat() != due): raise ValueError()
                                if due is None: raise ValueError()
                            except (ValueError, TypeError): errors['installment_schedule'] = 'Vencimento de parcela inválido.'
        if errors: raise ValidationError(errors)

    def to_dict(self): return {'_online_document': self.data}
