from dataclasses import dataclass
from src.domain.entities.label import Label


@dataclass(frozen=True)
class PrintRequest:
    label: Label
    mode: str = 'raster'
    simulate_failure: bool = False
