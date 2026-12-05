"""Optional independent decoder; install requirements-dev.txt to run these checks."""
import pytest
from src.domain.entities.label import Label
from src.application.services.rendering import LabelRenderer

zxing = pytest.importorskip('zxingcpp', reason='Instale requirements-dev.txt para validar leitura independente.')


@pytest.mark.parametrize('kind,value', [('EAN13', '7891234567895'), ('EAN13', '0000000000000'),
                                        ('CODE128', '000123'), ('CODE128', '01234567890123456789')])
def test_full_label_codes_decode(kind, value):
    label = Label(barcode_type=kind, barcode=value)
    results = zxing.read_barcodes(LabelRenderer().render(label).convert('RGB'))
    decoded = [item.text for item in results]
    assert value in decoded and label.uuid in decoded


def test_large_utf8_qr_decodes():
    label = Label(qr_content='ação ' * 60)
    result = zxing.read_barcode(LabelRenderer().qr_image(label).convert('RGB'))
    assert result.text == label.qr_text
