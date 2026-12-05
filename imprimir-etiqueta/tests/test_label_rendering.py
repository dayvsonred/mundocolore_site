from dataclasses import replace
from uuid import UUID

import pytest
from PIL import Image

from src.domain.entities.label import Label, ean13_check_digit
from src.domain.exceptions import ValidationError
from src.application.services.rendering import LabelRenderer
from src.application.services.escpos import EscPosEncoder, raster_bytes


@pytest.mark.parametrize('field,limit', [('first_name', 10), ('last_name', 10), ('neighborhood', 20)])
def test_limits(field, limit):
    replace(Label(), **{field: 'Á' * limit}).validate()
    with pytest.raises(ValidationError):
        replace(Label(), **{field: 'A' * (limit + 1)}).validate()


@pytest.mark.parametrize('value', ['', '123456789', '12345678901', '12345\x1b7890'])
def test_purchase_exact_and_control_characters(value):
    assert 'purchase_id' in replace(Label(), purchase_id=value).errors()


def test_uuid_and_ean():
    first, second = Label(), Label()
    assert UUID(first.uuid).version == 4 and first.uuid != second.uuid
    assert ean13_check_digit('789123456789') == '5'
    assert 'barcode' in replace(first, barcode='7891234567890').errors()
    label = replace(first, barcode='0000000000000')
    label.validate()
    assert label.to_dict()['barcode'] == '0000000000000'
    assert 'barcode' in replace(first, barcode='１２３４５６７８９０１２３').errors()


def test_real_codes_layout_and_width(tmp_path):
    renderer = LabelRenderer()
    label = Label()
    image = renderer.render(label)
    assert image.width == 384 and 500 < image.height < 1000 and image.mode == '1'
    assert renderer.barcode_image(label).width <= 384
    qr = renderer.qr_image(label)
    assert qr.width == qr.height and qr.getpixel((0, 0)) == 255
    image.save(tmp_path / 'label.png')
    assert Image.open(tmp_path / 'label.png').size == image.size
    assert renderer.render(replace(label, qr_content='á' * 200)).height > image.height


def test_raster_pixels_and_escpos():
    assert raster_bytes(Image.new('1', (8, 1), 0))[-1:] == b'\xff'
    assert raster_bytes(Image.new('1', (8, 1), 1))[-1:] == b'\x00'
    with pytest.raises(ValueError):
        raster_bytes(Image.new('1', (385, 1)))
    encoder = EscPosEncoder(LabelRenderer())
    for mode in ('native', 'raster'):
        payload = encoder.encode(Label(), mode)
        assert payload.startswith(b'\x1b@') and b'\x1dv0' in payload
        assert b'\x1dV' not in payload  # no cut command
    assert b'\x1d(k' in encoder.encode(Label(), 'native')
    assert b'\x1dkC\x0d7891234567895' in encoder.encode(Label(), 'native')


@pytest.mark.parametrize('value', ['0', '000123', '01234567890123456789'])
def test_code128(value):
    assert LabelRenderer().render(Label(barcode=value, barcode_type='CODE128')).width == 384


@pytest.mark.parametrize('value,encoded', [('0', b'{B0'), ('000123', b'{C000123'), ('00012', b'{C0001{B2')])
def test_native_code128_digit_pairs(value, encoded):
    payload = EscPosEncoder(LabelRenderer()).encode(Label(barcode_type='CODE128', barcode=value), 'native')
    assert b'\x1dkI' + bytes((len(encoded),)) + encoded in payload
