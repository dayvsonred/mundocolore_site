import logging
from dataclasses import replace
from unittest.mock import Mock

import pytest

from src.application.dto.print_request import PrintRequest
from src.application.services.escpos import EscPosEncoder
from src.application.services.rendering import LabelRenderer
from src.application.use_cases.print_label import PrintLabel
from src.domain.entities.label import Label
from src.domain.entities.printer import PrinterInfo
from src.domain.exceptions import PrinterError
from src.infrastructure.persistence.sqlite_store import SQLiteStore
from src.infrastructure.printers.mock import MockPrinter
from src.infrastructure.printers.windows_raw import WindowsRawPrinter


@pytest.fixture
def flow(tmp_path):
    store = SQLiteStore(tmp_path / 'test.db')
    renderer = LabelRenderer()
    use_case = PrintLabel(renderer, EscPosEncoder(renderer), store, logging.getLogger('test'))
    info = PrinterInfo('mock', 'Simulador', 'mock')
    transport = MockPrinter(tmp_path / 'images')
    transport.connect(info)
    return use_case, store, info, transport


def test_simulation_history_filters_reprint(flow):
    use_case, store, info, transport = flow
    label = Label(barcode='0000000000000', first_name='JOÃO')
    result = use_case.execute(PrintRequest(label), info, transport)
    assert result.status == 'simulated'
    from PIL import Image
    assert Image.open(result.artifact).width == 384
    rows = store.history('simulated', label.uuid)
    assert len(rows) == 1 and rows[0]['label_uuid'] == label.uuid
    saved = store.label_for_job(rows[0]['id'])
    assert saved == label and saved.barcode == '0000000000000'
    use_case.execute(PrintRequest(saved), info, transport)
    assert store.stats()['total'] == 2
    assert len(store.history(query='no-such-device')) == 0
    store.save_setting('default_printer', info.id)
    assert SQLiteStore(store.path).setting('default_printer') == info.id


def test_failure_and_disconnected_are_honest(flow):
    use_case, store, info, transport = flow
    with pytest.raises(PrinterError, match='simulada'):
        use_case.execute(PrintRequest(Label(), simulate_failure=True), info, transport)
    row = store.history('failed')[0]
    assert row['status'] == 'failed' and row['message']
    assert store.stats()['errors'] == 1
    transport.disconnect()
    with pytest.raises(PrinterError, match='desconectado'):
        use_case.execute(PrintRequest(Label()), info, transport)
    assert store.stats()['errors'] == 2


def test_invalid_label_never_creates_job(flow):
    use_case, store, info, transport = flow
    with pytest.raises(ValueError):
        use_case.execute(PrintRequest(replace(Label(), first_name='x' * 11)), info, transport)
    assert store.stats()['total'] == 0


def test_interrupted_job_recovery(flow):
    _, store, info, _ = flow
    store.create_job(Label(), info, 'raster')
    assert SQLiteStore(store.path).history()[0]['status'] == 'interrupted'


def backend():
    api = Mock()
    api.GetPrinter.return_value = {'Status': 0, 'Attributes': 0}
    api.OpenPrinter.return_value = 42
    api.StartDocPrinter.return_value = 77
    return api


def test_spooler_raw_partial_writes_and_no_physical_claim():
    api = backend()
    printer = WindowsRawPrinter(api)
    printer.connect(PrinterInfo('win:test', 'Thermal', 'windows'))
    api.WritePrinter.side_effect = [2, 3]
    receipt = printer.send(b'12345', None, 'request')
    assert receipt.status == 'sent_spooler' and receipt.job_id == '77'
    assert 'não confirmada' in receipt.message
    assert api.WritePrinter.call_args_list[1].args[1] == b'345'
    assert api.StartDocPrinter.call_args.args[2][2] == 'RAW'
    api.EndDocPrinter.assert_called_once()
    assert api.ClosePrinter.call_count == 3


def test_spooler_failure_aborts_and_closes():
    api = backend()
    printer = WindowsRawPrinter(api)
    printer.connect(PrinterInfo('win:test', 'Thermal', 'windows'))
    api.WritePrinter.side_effect = OSError('write failed')
    with pytest.raises(OSError):
        printer.send(b'test', None, 'request')
    api.AbortPrinter.assert_called_once_with(42)
    assert api.ClosePrinter.call_count == 3
    api.GetPrinter.return_value = {'Status': 0x80}
    with pytest.raises(PrinterError):
        printer.test_connection()


def test_spooler_offline_attribute_rejected():
    api = backend()
    api.GetPrinter.return_value = {'Status': 0, 'Attributes': 0x400}
    with pytest.raises(PrinterError, match='offline'):
        WindowsRawPrinter(api).connect(PrinterInfo('win:x', 'Thermal', 'windows'))
