from dataclasses import dataclass


@dataclass(frozen=True)
class PrinterInfo:
    id: str
    name: str
    transport: str
    port: str = ""
    driver: str = ""
    status: int = 0
    vendor_id: int | None = None
    product_id: int | None = None
    serial: str | None = None
    interface: int | None = None
    endpoint: int | None = None
    bus: int | None = None
    address: int | None = None


@dataclass(frozen=True)
class PrintReceipt:
    status: str
    message: str
    job_id: str | None = None
    artifact: str | None = None
