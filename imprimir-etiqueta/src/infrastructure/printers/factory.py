from src.domain.exceptions import PrinterError
from src.infrastructure.printers.mock import MockPrinter
from src.infrastructure.printers.windows_raw import WindowsRawPrinter
from src.infrastructure.printers.usb import UsbEscPosPrinter


class PrinterFactory:
    def __init__(self, output_dir):
        self.output_dir = output_dir

    def create(self, transport):
        if transport == 'mock':
            return MockPrinter(self.output_dir)
        if transport == 'windows':
            return WindowsRawPrinter()
        if transport == 'usb':
            return UsbEscPosPrinter()
        raise PrinterError('Transporte não disponível. Bluetooth está reservado para uma extensão futura.')
