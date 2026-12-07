"""ESC/POS encoding, deliberately without cutter or cash drawer commands."""
from PIL import Image, ImageOps
from src.domain.entities.label import Label
from src.application.services.rendering import LabelRenderer


def raster_bytes(image: Image.Image) -> bytes:
    if not 1 <= image.width <= 384 or image.height < 1:
        raise ValueError("A imagem deve ter largura entre 1 e 384 dots.")
    width_bytes = (image.width + 7) // 8
    padded = Image.new("L", (width_bytes * 8, image.height), 255)
    padded.paste(image.convert("L"), (0, 0))
    black_bits = ImageOps.invert(padded).point(lambda p: 255 if p >= 128 else 0).convert("1", dither=Image.Dither.NONE)
    parts = []
    # Small bands avoid overflowing the receive buffer on inexpensive printers.
    for top in range(0, image.height, 128):
        band = black_bits.crop((0, top, width_bytes * 8, min(top + 128, image.height)))
        parts.append(b"\x1dv0\x00" + bytes((width_bytes, 0, band.height & 255, band.height >> 8)) + band.tobytes())
    return b"".join(parts)


class EscPosEncoder:
    def __init__(self, renderer: LabelRenderer):
        self.renderer = renderer

    def encode(self, label: Label, mode: str = "raster", image=None) -> bytes:
        if getattr(label, 'is_online', False): mode = 'raster'
        label.validate()
        init = b"\x1b@\x1bt\x10\x1dW\x80\x01"
        if mode == "raster":
            return init + raster_bytes(image if image is not None else self.renderer.render(label)) + b"\n\x1bd\x02"
        if mode != "native":
            raise ValueError("Modo de impressão inválido.")
        # Native text, barcode and QR. The raster strategy is the faithful fallback.
        # python-escpos provides the native QR protocol without a transport dependency.
        from escpos.printer import Dummy
        qr = Dummy()
        qr.qr(label.qr_text, ec=1, size=4, native=True)
        line = raster_bytes(Image.new("1", (384, 1), 0)) + b"\n"
        text = lambda value: value.encode("cp1252") + b"\n"
        parts = [init, b"\x1ba\x00\x1bE\x01\x1d!\x11",
                 text(label.first_name), text(label.last_name), b"\x1d!\x00\x1bE\x00", line,
                 text(label.neighborhood), line, b"\x1bE\x01", text(label.purchase_id), b"\x1bE\x00", line]
        if label.barcode_type == 'EAN13':
            code, symbology = label.barcode.encode('ascii'), 67
        else:
            # Code C compresses digit pairs. Switch to B only for a trailing odd digit.
            even = len(label.barcode) // 2 * 2
            value = ('{C' + label.barcode[:even] if even else '')
            if even != len(label.barcode):
                value += '{B' + label.barcode[-1]
            code, symbology = value.encode('ascii'), 73
        native_barcode = b'\x1dh\x42\x1dw\x02\x1dH\x00\x1dk' + bytes((symbology, len(code))) + code
        parts += [b'\x1ba\x01', native_barcode, b"\n", text(label.barcode), b"\x1ba\x00", line,
                  b"\x1ba\x01", qr.output, b"\n\x1ba\x00", line, b"\x1ba\x01",
                  text(label.display_date), b"\x1ba\x00", line,
                  text(label.uuid[:24]), text(label.uuid[24:]), b"\x1bd\x02"]
        return b"".join(parts)
