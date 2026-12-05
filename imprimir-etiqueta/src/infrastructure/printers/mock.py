from pathlib import Path
from src.domain.interfaces.printer import PrinterInterface
from src.domain.entities.printer import PrintReceipt
from src.domain.exceptions import PrinterError


class MockPrinter(PrinterInterface):
    def __init__(self, output_dir):
        self.output_dir = Path(output_dir)
        self.connected = False
        self.fail_next = False

    def connect(self, printer):
        self.connected = True
        return 'Simulação conectada — nenhum equipamento físico.'

    def disconnect(self):
        self.connected = False

    def test_connection(self):
        if not self.connected:
            raise PrinterError('Simulador desconectado.')
        return 'Simulador disponível. Nenhum teste físico realizado.'

    def send(self, payload, image, request_id):
        self.test_connection()
        if self.fail_next:
            self.fail_next = False
            raise PrinterError('Falha de comunicação simulada.')
        self.output_dir.mkdir(parents=True, exist_ok=True)
        path = self.output_dir / f'{request_id}.png'
        image.save(path)
        return PrintReceipt('simulated', 'Simulação concluída; PNG salvo. Nenhuma impressão física.', artifact=str(path))
