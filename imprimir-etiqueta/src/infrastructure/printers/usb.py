from src.domain.interfaces.printer import PrinterInterface
from src.domain.entities.printer import PrintReceipt
from src.domain.exceptions import PrinterError


class UsbEscPosPrinter(PrinterInterface):
    def __init__(self):
        self.device = None
        self.printer = None

    def connect(self, printer):
        import usb.core
        import usb.util
        if None in (printer.vendor_id, printer.product_id, printer.interface, printer.endpoint):
            raise PrinterError('Selecione uma interface USB identificada na busca.')
        devices = list(usb.core.find(find_all=True, idVendor=printer.vendor_id, idProduct=printer.product_id))
        matches = [d for d in devices if d.bus == printer.bus and d.address == printer.address]
        if len(matches) != 1:
            raise PrinterError('Dispositivo USB ausente ou ambíguo. Atualize a busca.')
        device = matches[0]
        # Do not detach the installed Windows driver or change device configuration.
        configuration = device.get_active_configuration()
        interface = configuration[(printer.interface, 0)]
        if interface.bInterfaceClass != 7 or not any(ep.bEndpointAddress == printer.endpoint for ep in interface):
            raise PrinterError('A interface USB mudou. Atualize a busca.')
        try:
            usb.util.claim_interface(device, printer.interface)
        except Exception as exc:
            usb.util.dispose_resources(device)
            raise PrinterError('Não foi possível abrir USB direto. Verifique libusb/WinUSB e conflitos com o driver Windows.') from exc
        self.device, self.printer = device, printer
        return self.test_connection()

    def test_connection(self):
        if self.device is None:
            raise PrinterError('USB desconectado.')
        self.device.get_active_configuration()
        return 'Interface USB acessível; impressão física ainda não confirmada.'

    def disconnect(self):
        if self.device is not None:
            import usb.util
            try:
                usb.util.release_interface(self.device, self.printer.interface)
            finally:
                usb.util.dispose_resources(self.device)
                self.device, self.printer = None, None

    def send(self, payload, image, request_id):
        self.test_connection()
        for offset in range(0, len(payload), 4096):
            chunk = payload[offset:offset + 4096]
            count = self.device.write(self.printer.endpoint, chunk, timeout=5000)
            if count != len(chunk):
                raise PrinterError('Envio USB parcial. Verifique o equipamento antes de reimprimir.')
        return PrintReceipt('sent_device', 'Bytes enviados por USB; conclusão física não confirmada.')
