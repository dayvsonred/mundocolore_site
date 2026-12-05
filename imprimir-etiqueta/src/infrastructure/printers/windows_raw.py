from src.domain.interfaces.printer import PrinterInterface
from src.domain.entities.printer import PrintReceipt
from src.domain.exceptions import PrinterError


class WindowsRawPrinter(PrinterInterface):
    # Error, offline, paused, paper problems, unavailable, user intervention, etc.
    UNAVAILABLE = 0x1 | 0x2 | 0x4 | 0x8 | 0x10 | 0x20 | 0x40 | 0x80 | 0x800 | 0x1000 | 0x100000 | 0x400000

    def __init__(self, backend=None):
        if backend is None:
            try:
                import win32print as backend
            except ImportError as exc:
                raise PrinterError('O transporte Windows requer pywin32 no Windows.') from exc
        self.backend = backend
        self.printer = None

    def connect(self, printer):
        self.printer = printer
        try:
            return self.test_connection()
        except Exception:
            self.printer = None
            raise

    def disconnect(self):
        self.printer = None

    def test_connection(self):
        if self.printer is None:
            raise PrinterError('Selecione e conecte uma impressora.')
        handle = self.backend.OpenPrinter(self.printer.name)
        try:
            info = self.backend.GetPrinter(handle, 2)
            if info.get('Status', 0) & self.UNAVAILABLE:
                raise PrinterError(f"Fila indisponível (status {info['Status']}). Verifique papel, cabo e driver.")
            if info.get('Attributes', 0) & 0x400:  # PRINTER_ATTRIBUTE_WORK_OFFLINE
                raise PrinterError('A fila está configurada para trabalhar offline.')
            return 'Fila Windows acessível. Acesso ao spooler não confirma resposta física da impressora.'
        finally:
            self.backend.ClosePrinter(handle)

    def send(self, payload, image, request_id):
        self.test_connection()
        handle = self.backend.OpenPrinter(self.printer.name)
        started = False
        try:
            job_id = self.backend.StartDocPrinter(handle, 1, (f'Etiqueta {request_id}', None, 'RAW'))
            started = True
            self.backend.StartPagePrinter(handle)
            offset = 0
            while offset < len(payload):
                count = self.backend.WritePrinter(handle, payload[offset:])
                if not count or count > len(payload) - offset:
                    raise PrinterError('O spooler não aceitou todos os bytes.')
                offset += count
            self.backend.EndPagePrinter(handle)
            self.backend.EndDocPrinter(handle)
            started = False
            return PrintReceipt('sent_spooler', 'Enviado ao spooler; conclusão física não confirmada.', str(job_id))
        except Exception:
            if started:
                try:
                    self.backend.AbortPrinter(handle)
                except Exception:
                    pass
            raise
        finally:
            self.backend.ClosePrinter(handle)
