from src.domain.exceptions import PrinterError


class PrintLabel:
    """Transport-independent use case, reusable by a future authenticated local API."""
    def __init__(self, renderer, encoder, store, logger):
        self.renderer, self.encoder, self.store, self.logger = renderer, encoder, store, logger

    def execute(self, request, printer_info, transport):
        request.label.validate()
        if transport is None or printer_info is None:
            raise PrinterError('Conecte uma impressora antes de imprimir.')
        request_id = self.store.create_job(request.label, printer_info, request.mode)
        try:
            image = self.renderer.render(request.label)
            payload = self.encoder.encode(request.label, request.mode, image)
            if request.simulate_failure and printer_info.transport == 'mock':
                transport.fail_next = True
            result = transport.send(payload, image, request_id)
            self.store.finish_job(request_id, result.status, result.message, result.job_id, result.artifact)
            self.logger.info('request=%s status=%s', request_id, result.status)
            return result
        except Exception as exc:
            # No label content, device name, OS exception text or personal fields in logs.
            message = str(exc) if isinstance(exc, PrinterError) else f'Falha no processamento ({type(exc).__name__}). Verifique fila, cabo e driver.'
            self.store.finish_job(request_id, 'failed', message)
            self.logger.error('request=%s status=failed type=%s', request_id, type(exc).__name__)
            raise PrinterError(message) from exc
