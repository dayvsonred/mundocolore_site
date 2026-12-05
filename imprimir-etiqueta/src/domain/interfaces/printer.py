from abc import ABC, abstractmethod
from src.domain.entities.printer import PrinterInfo, PrintReceipt


class PrinterInterface(ABC):
    @abstractmethod
    def connect(self, printer: PrinterInfo) -> str: ...

    @abstractmethod
    def disconnect(self) -> None: ...

    @abstractmethod
    def test_connection(self) -> str: ...

    @abstractmethod
    def send(self, payload: bytes, image, request_id: str) -> PrintReceipt: ...
