from unittest.mock import Mock

from src.infrastructure.printers.factory import PrinterFactory
from src.infrastructure.printers.discovery import discover_printers
from src.domain.exceptions import PrinterError
import pytest


def test_discovery_always_includes_simulator():
    printers, warnings = discover_printers()
    assert printers[0].id == 'mock' and printers[0].transport == 'mock'
    assert isinstance(warnings, list)


def test_strategy_is_explicit(tmp_path):
    factory = PrinterFactory(tmp_path)
    assert factory.create('mock').connected is False
    with pytest.raises(PrinterError):
        factory.create('bluetooth')
