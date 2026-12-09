from datetime import datetime
from uuid import uuid4
from src.domain.entities.online_document import OnlineDocument
from src.domain.exceptions import PrinterError

PRESENTATION_FIELDS = ('customer_name', 'neighborhood', 'order_name')


def presentation_values(values):
    """Only printed headings can change; product, QR and audit identity stay authoritative."""
    result = {key: values[key].strip() for key in PRESENTATION_FIELDS if key in values}
    if any((key != 'neighborhood' and not value) or len(value) > 2000 or any(ord(c) < 32 for c in value) for key,value in result.items()):
        raise ValueError('Informe cliente e pedido; o bairro pode ficar vazio. Use textos válidos para imprimir.')
    return result


class OnlinePrinting:
    def __init__(self, controller, api):
        self.controller = controller; self.api = api; self.store = controller.store
        self.device_id = self.store.setting('cloud_device_id') or str(uuid4())
        self.store.save_setting('cloud_device_id', self.device_id)

    def lookup(self, code, kind):
        pending = self.store.setting('cloud_lookup') or {}
        if pending.get('ean') != code or pending.get('kind') != kind:
            pending = {'request_id': str(uuid4()), 'ean': code, 'kind': kind}
            self.store.save_setting('cloud_lookup', pending)
        result = self.api.request('/printing/verifications', 'POST', pending)
        self.store.save_setting('cloud_lookup', {})
        return result

    def select(self, verification_id, candidate):
        return self.api.request(f'/printing/verifications/{verification_id}/selection', 'POST', {'client_id': candidate['client_id'], 'order_id': candidate['order_id']})

    def refresh_order(self, verification_id):
        current = self.api.request(f'/printing/verifications/{verification_id}')
        if current.get('status') != 'ready' or not current.get('client_id') or not current.get('order_id'):
            raise ValueError('Faça uma nova busca e selecione o cliente e o pedido para atualizar os valores.')
        refreshed = self.lookup(current['ean'], 'order')
        if refreshed.get('status') == 'needs_selection':
            choice = next((candidate for candidate in refreshed.get('candidates', [])
                if candidate.get('client_id') == current['client_id'] and candidate.get('order_id') == current['order_id']), None)
            if choice:
                return self.select(refreshed['id'], choice)
        elif (refreshed.get('status') == 'ready' and refreshed.get('client_id') == current['client_id']
                and refreshed.get('order_id') == current['order_id']):
            return refreshed
        raise ValueError('Este cliente e pedido não estão disponíveis para o código. Faça uma nova busca.')

    def update_neighborhood(self, verification_id, value):
        value = presentation_values({'neighborhood':value})['neighborhood']
        return self.api.request(f'/printing/verifications/{verification_id}/neighborhood', 'PATCH', {'neighborhood':value})

    def update_installments(self, verification_id, value):
        count = int(value or '3')
        if not 1 <= count <= 360: raise ValueError('Parcelamento deve ser um inteiro entre 1 e 360.')
        return self.api.request(f'/printing/verifications/{verification_id}/installments', 'PATCH', {'installments':count})

    def receipt(self, verification_id, mode, limit=None):
        intent = {'verification_id':verification_id, 'mode':mode, 'limit':limit}
        pending = self.store.setting('cloud_receipt') or {}
        if pending.get('intent') != intent:
            pending = {'intent':intent, 'request_id':str(uuid4())}
            self.store.save_setting('cloud_receipt', pending)
        body = {'request_id':pending['request_id'], 'mode':mode}
        if limit is not None: body['limit'] = limit
        result = self.api.request(f'/printing/verifications/{verification_id}/receipts', 'POST', body)
        self.store.save_setting('cloud_receipt', {})
        return result

    def sync(self):
        import json
        synced = 0; uncertain = 0
        for row in self.store.cloud_rows():
            result = json.loads(row['result'])
            if not result:
                document = json.loads(row['document'])
                result = {'status': 'uncertain', 'printed_at': document['printed_at']}
                self.store.cloud_result(row['id'], result)
            self.api.request('/printing/prints/' + row['id'], 'PATCH', result)
            self.store.cloud_result(row['id'], result, 'synced')
            synced += 1
            if result['status'] == 'uncertain': uncertain += 1
        return f'{synced} resultado(s) sincronizado(s). {uncertain} tentativa(s) incerta(s) exigem conferência no administrador.'

    def print(self, verification_id, *, reprint_item='', presentation=None, allow_reprint=False):
        headings = presentation_values(presentation or {})
        if not self.controller.transport or not self.controller.selected:
            raise PrinterError('Conecte uma impressora ou o simulador antes de imprimir.')
        # A stable request id recovers a lost preparation response without a second reservation.
        request = {'request_id': str(uuid4()), 'transport': self.controller.selected.transport,
                   'device_id': self.device_id, 'reprint': bool(reprint_item), 'item_id': reprint_item, 'allow_reprint':bool(allow_reprint)}
        pending = self.store.setting('cloud_prepare') or {}
        if pending.get('verification_id') == verification_id and pending.get('request', {}).get('transport') == request['transport'] and pending.get('request', {}).get('item_id') == reprint_item and bool(pending.get('request', {}).get('allow_reprint')) == bool(allow_reprint):
            request = pending['request']
        else: self.store.save_setting('cloud_prepare', {'verification_id':verification_id,'request':request})
        prepared = self.api.request(f'/printing/verifications/{verification_id}/prints', 'POST', request)
        self.store.save_setting('cloud_prepare', {})
        if prepared['status'] != 'prepared':
            raise PrinterError('Esta tentativa já foi processada. Consulte o histórico antes de repetir.')
        document = dict(prepared['document']); print_id = prepared['print_id']
        document.update(headings)
        document['verification_record_id'] = verification_id
        document['printed_at'] = datetime.now().astimezone().isoformat(timespec='seconds')
        if not self.store.cloud_begin(print_id, document):
            raise PrinterError('Tentativa já iniciada neste computador. Sincronize o resultado; não reenvie a impressão.')
        try:
            receipt = self.controller.print(OnlineDocument(document), 'raster')
            result = {'status': receipt.status, 'printed_at': document['printed_at'], 'spooler_id': receipt.job_id or ''}
            message = receipt.message
        except Exception:
            result = {'status':'uncertain','printed_at':document['printed_at']}
            message = 'Resultado da impressão incerto. Confira o spooler e resolva a tentativa no administrador antes de reimprimir.'
        self.store.cloud_result(print_id, result)
        try:
            self.api.request('/printing/prints/' + print_id, 'PATCH', result)
            self.store.cloud_result(print_id, result, 'synced')
        except ValueError:
            message += ' Confirmação pendente de sincronização; a impressão não será repetida.'
        return {'message':message,'print_id':print_id,'item_id':document.get('item_id',''),'status':result['status'],'document':document}
