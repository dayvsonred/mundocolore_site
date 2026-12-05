from src.application.dto.print_request import PrintRequest
from src.infrastructure.printers.discovery import discover_printers, discover_usb_inventory


class DashboardController:
    def __init__(self, store, factory, print_label):
        self.store, self.factory, self.print_label = store, factory, print_label
        self.printers = []
        self.selected = None
        self.transport = None
        self.usb_devices = []

    def discover(self):
        self.printers, warnings = discover_printers()
        self.usb_devices, inventory_warnings = discover_usb_inventory()
        warnings.extend(inventory_warnings)
        return self.printers, warnings

    def connect(self, info):
        self.disconnect()
        transport = self.factory.create(info.transport)
        try:
            message = transport.connect(info)
        except Exception:
            transport.disconnect()
            raise
        self.transport, self.selected = transport, info
        return message

    def disconnect(self):
        if self.transport:
            self.transport.disconnect()
        self.transport, self.selected = None, None
        return 'Desconectada.'

    def test(self):
        from src.domain.exceptions import PrinterError
        if not self.transport:
            raise PrinterError('Conecte uma impressora primeiro.')
        return self.transport.test_connection()

    def print(self, label, mode, fail=False):
        return self.print_label.execute(PrintRequest(label, mode, fail), self.selected, self.transport)
