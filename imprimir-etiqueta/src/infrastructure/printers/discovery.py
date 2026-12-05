import re
import sys
from src.domain.entities.printer import PrinterInfo


def discover_usb_inventory():
    """Read Windows PnP IDs without replacing a driver or claiming USB interfaces."""
    if sys.platform != 'win32':
        return [], []
    import pythoncom
    pythoncom.CoInitialize()
    try:
        import win32com.client
        service = win32com.client.GetObject('winmgmts:')
        devices = []
        for device in service.ExecQuery('SELECT Name, PNPDeviceID, Service FROM Win32_PnPEntity'):
            pnp_id = device.PNPDeviceID or ''
            ids = re.search(r'^USB\\VID_([0-9A-F]{4})&PID_([0-9A-F]{4})', pnp_id, re.I)
            if ids:
                devices.append({'name': device.Name or 'Dispositivo USB', 'vendor_id': int(ids[1], 16),
                                'product_id': int(ids[2], 16), 'pnp_id': pnp_id,
                                'printer_class': (device.Service or '').lower() == 'usbprint'})
        return sorted(devices, key=lambda d: (not d['printer_class'], d['name'])), []
    except Exception as exc:
        return [], [f'Inventário USB Windows indisponível ({type(exc).__name__}).']
    finally:
        # Release COM wrappers while the worker's COM apartment is still alive.
        device = None
        service = None
        pythoncom.CoUninitialize()


def discover_printers():
    printers = [PrinterInfo('mock', 'Simulador · 58 mm', 'mock', 'PNG local')]
    warnings = []
    if sys.platform == 'win32':
        try:
            import win32print
            for item in win32print.EnumPrinters(win32print.PRINTER_ENUM_LOCAL | win32print.PRINTER_ENUM_CONNECTIONS, None, 2):
                port = item.get('pPortName', '')
                # Some drivers embed IDs in names/ports. Otherwise keep them unknown.
                ids = re.search(r'VID_([0-9A-F]{4}).*PID_([0-9A-F]{4})', port, re.I)
                printers.append(PrinterInfo('win:' + item['pPrinterName'], item['pPrinterName'], 'windows',
                                            port, item.get('pDriverName', ''), item.get('Status', 0),
                                            int(ids[1], 16) if ids else None, int(ids[2], 16) if ids else None))
        except Exception as exc:
            warnings.append(f'Não foi possível consultar o spooler ({type(exc).__name__}).')
    try:
        import usb.core
        import usb.util
        # Only printer-class interfaces, never claim unrelated USB devices.
        for device in usb.core.find(find_all=True):
            for configuration in device:
                for interface in configuration:
                    if interface.bInterfaceClass != 7:
                        continue
                    endpoint = next((ep for ep in interface if
                                     usb.util.endpoint_direction(ep.bEndpointAddress) == usb.util.ENDPOINT_OUT and
                                     usb.util.endpoint_type(ep.bmAttributes) == usb.util.ENDPOINT_TYPE_BULK), None)
                    if endpoint is None:
                        continue
                    printers.append(PrinterInfo(
                        f'usb:{device.bus}:{device.address}:{interface.bInterfaceNumber}',
                        f'USB {device.idVendor:04X}:{device.idProduct:04X} · interface {interface.bInterfaceNumber}',
                        'usb', f'USB bus {device.bus}, endereço {device.address}',
                        vendor_id=device.idVendor, product_id=device.idProduct,
                        interface=interface.bInterfaceNumber, endpoint=endpoint.bEndpointAddress,
                        bus=device.bus, address=device.address))
    except Exception as exc:
        warnings.append(f'USB direto indisponível ({type(exc).__name__}); prefira a fila Windows.')
    return printers, warnings
