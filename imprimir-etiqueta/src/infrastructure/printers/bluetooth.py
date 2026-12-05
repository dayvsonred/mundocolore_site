from src.domain.interfaces.printer import PrinterInterface
from src.domain.exceptions import PrinterError


class BluetoothPrinter(PrinterInterface):
    """Reserved strategy. Intentionally fails rather than silently simulating hardware."""
    def connect(self, printer):
        raise PrinterError('Bluetooth ainda não implementado. Utilize USB pelo spooler Windows.')

    def disconnect(self):
        pass

    def test_connection(self):
        raise PrinterError('Bluetooth ainda não implementado.')

    def send(self, payload, image, request_id):
        raise PrinterError('Bluetooth ainda não implementado.')
