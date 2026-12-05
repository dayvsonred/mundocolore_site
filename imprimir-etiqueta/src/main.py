import argparse
import sys
from pathlib import Path

# Supports both `python -m src.main` and PyInstaller's file entry point.
if __package__ in (None, ''):
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from src.application.services.rendering import LabelRenderer
from src.application.services.escpos import EscPosEncoder
from src.application.use_cases.print_label import PrintLabel
from src.domain.entities.label import Label
from src.domain.entities.printer import PrinterInfo
from src.infrastructure.configuration.paths import data_directory
from src.infrastructure.logging import configure_logging
from src.infrastructure.persistence.sqlite_store import SQLiteStore
from src.infrastructure.printers.factory import PrinterFactory
from src.presentation.controllers.dashboard import DashboardController


def create_controller(directory):
    renderer = LabelRenderer()
    store = SQLiteStore(directory / 'dashboard.db')
    logger = configure_logging(directory / 'dashboard.log')
    use_case = PrintLabel(renderer, EscPosEncoder(renderer), store, logger)
    return DashboardController(store, PrinterFactory(directory / 'simulations'), use_case), renderer


def main():
    parser = argparse.ArgumentParser(description='Thermal Printer Dashboard')
    parser.add_argument('--smoke', action='store_true', help='Executa simulação sem interface nem impressão física.')
    args = parser.parse_args()
    directory = data_directory()
    controller, renderer = create_controller(directory)
    if args.smoke:
        controller.connect(PrinterInfo('mock', 'Simulador · 58 mm', 'mock'))
        receipt = controller.print(Label(), 'raster')
        print(receipt.message)
        print(receipt.artifact)
        controller.disconnect()
        return
    from src.presentation.views.dashboard import DashboardApp
    DashboardApp(controller, renderer, directory).mainloop()


if __name__ == '__main__':
    main()
