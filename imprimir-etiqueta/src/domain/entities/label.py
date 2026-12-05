from dataclasses import asdict, dataclass, field
from datetime import datetime
from uuid import UUID, uuid4

from src.domain.exceptions import ValidationError


def ean13_check_digit(value: str) -> str:
    if len(value) != 12 or not value.isascii() or not value.isdigit():
        raise ValueError("EAN-13 requer 12 dígitos para calcular o verificador.")
    return str((-sum(int(n) * (1 if i % 2 == 0 else 3) for i, n in enumerate(value))) % 10)


@dataclass(frozen=True)
class Label:
    first_name: str = "MARIA CLAR"
    last_name: str = "SOUZA LIMA"
    neighborhood: str = "BELA VISTA NORTE"
    purchase_id: str = "A9#X7P2KQ1"
    barcode: str = "7891234567895"
    qr_content: str = ""
    barcode_type: str = "EAN13"
    created_at: str = field(default_factory=lambda: datetime.now().astimezone().isoformat(timespec="seconds"))
    uuid: str = field(default_factory=lambda: str(uuid4()))

    @property
    def qr_text(self) -> str:
        return self.qr_content or self.uuid

    @property
    def display_date(self) -> str:
        return datetime.fromisoformat(self.created_at).strftime("%d/%m/%Y %H:%M")

    def errors(self) -> dict[str, str]:
        errors = {}
        for key, title, limit in (("first_name", "Nome", 10), ("last_name", "Sobrenome", 10),
                                  ("neighborhood", "Bairro", 20), ("purchase_id", "Identificador", 10)):
            value = getattr(self, key)
            if not value.strip():
                errors[key] = f"{title}: preenchimento obrigatório."
            elif len(value) > limit or (key == "purchase_id" and len(value) != limit):
                errors[key] = f"{title}: {'exatamente' if key == 'purchase_id' else 'máximo de'} {limit} caracteres."
            elif any(ord(c) < 32 or ord(c) == 127 for c in value):
                errors[key] = f"{title}: caracteres de controle não são permitidos."
            else:
                try:
                    value.encode("cp1252")
                except UnicodeEncodeError:
                    errors[key] = f"{title}: utilize caracteres da página Windows-1252."
        if not self.barcode or not self.barcode.isascii() or not self.barcode.isdigit():
            errors["barcode"] = "Código de barras: informe somente números (0–9)."
        elif self.barcode_type == "EAN13":
            if len(self.barcode) != 13:
                errors["barcode"] = "EAN-13: informe 13 dígitos, incluindo o verificador."
            elif ean13_check_digit(self.barcode[:12]) != self.barcode[-1]:
                errors["barcode"] = "EAN-13: dígito verificador inválido."
        elif self.barcode_type == "CODE128":
            if len(self.barcode) > 20:
                errors["barcode"] = "CODE128: máximo de 20 dígitos para papel de 384 dots."
        else:
            errors["barcode_type"] = "Selecione EAN13 ou CODE128."
        if len(self.qr_text.encode("utf-8")) > 500:
            errors["qr_content"] = "QR Code: máximo de 500 bytes em UTF-8."
        try:
            if UUID(self.uuid).version != 4:
                raise ValueError()
        except (ValueError, AttributeError):
            errors["uuid"] = "UUID v4 inválido."
        try:
            datetime.fromisoformat(self.created_at)
        except (ValueError, TypeError):
            errors["created_at"] = "Data e hora inválidas."
        return errors

    def validate(self) -> None:
        if errors := self.errors():
            raise ValidationError(errors)

    def to_dict(self) -> dict:
        return asdict(self)
