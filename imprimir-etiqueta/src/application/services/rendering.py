"""One renderer for preview, export and raster printing. No external font dependency."""
import os
from pathlib import Path

import barcode
import qrcode
from PIL import Image, ImageDraw, ImageFont

from src.domain.entities.label import Label
from src.domain.exceptions import ValidationError


class LabelRenderer:
    WIDTH = 384
    MARGIN = 12

    def font(self, size: int, bold: bool = False):
        fonts = Path(os.environ.get("WINDIR", "C:/Windows")) / "Fonts"
        for name in ([str(fonts / "consolab.ttf"), "DejaVuSansMono-Bold.ttf"] if bold else
                     [str(fonts / "consola.ttf"), "DejaVuSansMono.ttf"]):
            try:
                return ImageFont.truetype(name, size)
            except OSError:
                pass
        return ImageFont.load_default(size=size)

    def barcode_image(self, label: Label) -> Image.Image:
        kind = "ean13" if label.barcode_type == "EAN13" else "code128"
        modules = barcode.get(kind, label.barcode).build()[0]
        # Integer module widths; never rescale or interpolate a machine-readable code.
        quiet = 11 if kind == "ean13" else 10
        scale = (self.WIDTH - 24) // (len(modules) + quiet * 2)
        if scale < 1:
            raise ValidationError({"barcode": "Código de barras muito largo para 384 dots."})
        image = Image.new("1", ((len(modules) + quiet * 2) * scale, 66), 1)
        draw = ImageDraw.Draw(image)
        for i, bit in enumerate(modules):
            if bit == "1":
                x = (i + quiet) * scale
                draw.rectangle((x, 0, x + scale - 1, 65), fill=0)
        return image

    def qr_image(self, label: Label) -> Image.Image:
        code = qrcode.QRCode(error_correction=qrcode.constants.ERROR_CORRECT_M, box_size=1, border=4)
        code.add_data(label.qr_text)
        code.make(fit=True)
        modules = code.modules_count + 8
        scale = max(1, min(5, (self.WIDTH - 24) // modules))
        result = code.make_image(fill_color="black", back_color="white").convert("1")
        return result.resize((modules * scale, modules * scale), Image.Resampling.NEAREST)

    def render(self, label: Label) -> Image.Image:
        if getattr(label, 'is_online', False):
            from src.application.services.online_rendering import render_online
            return render_online(self, label)
        label.validate()
        image = Image.new("1", (self.WIDTH, 1800), 1)
        draw = ImageDraw.Draw(image)
        y = 14

        def text(value, size=21, bold=False, center=False):
            nonlocal y
            font = self.font(size, bold)
            while draw.textlength(value, font=font) > self.WIDTH - 2 * self.MARGIN and size > 10:
                size -= 1
                font = self.font(size, bold)
            x = (self.WIDTH - draw.textlength(value, font=font)) // 2 if center else self.MARGIN
            draw.text((x, y), value, font=font, fill=0, anchor="lt")
            y += size + 9

        def separator():
            nonlocal y
            y += 3
            draw.line((6, y, self.WIDTH - 7, y), fill=0, width=2)
            y += 14

        text(label.first_name, 32, True)
        text(label.last_name, 32, True)
        separator()
        text(label.neighborhood, 21)
        separator()
        text(label.purchase_id, 27, True)
        separator()
        bars = self.barcode_image(label)
        image.paste(bars, ((self.WIDTH - bars.width) // 2, y))
        y += bars.height + 9
        text(label.barcode, 21, center=True)
        separator()
        qr = self.qr_image(label)
        image.paste(qr, ((self.WIDTH - qr.width) // 2, y))
        y += qr.height
        separator()
        text(label.display_date, 21, center=True)
        separator()
        text(label.uuid[:24], 20)
        text(label.uuid[24:], 20)
        return image.crop((0, 0, self.WIDTH, y + 14))
