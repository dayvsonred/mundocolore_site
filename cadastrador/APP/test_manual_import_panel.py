import json
import os
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import patch

os.environ.setdefault("QT_QPA_PLATFORM", "offscreen")
from PySide6.QtWidgets import QApplication
from manual_import_panel import ManualImportDialog


class ManualImportPanelTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.app = QApplication.instance() or QApplication([])

    def wait_task(self, dialog):
        deadline = time.monotonic() + 5
        while dialog.busy and time.monotonic() < deadline:
            self.app.processEvents()
            time.sleep(0.01)
        self.assertFalse(dialog.busy, "API thread did not finish")

    def dialog(self, kind, api):
        d = ManualImportDialog(None, kind=kind, request_json=api, token="test-token",
            brands=[{"name": "Marca", "brand_key": "TEST"}],
            collections=[{"name": "Verão", "year": "2026", "brand_key": "TEST", "collection_key": "TEST#2026#summer"}],
            on_expired=lambda: None)
        self.wait_task(d)
        self.addCleanup(d.close)
        return d

    def test_preview_then_import_with_existing_client_choice(self):
        requests = []
        def api(path, **kwargs):
            requests.append((path, kwargs))
            self.assertEqual(kwargs["headers"]["Authorization"], "Bearer test-token")
            if path.startswith("/orders-manual?"):
                return {"items": [{"id": "o1", "name": "Pedido"}], "next_cursor": ""}
            body = json.loads(kwargs["data"])
            if body.get("dry_run"):
                return {"preview": {"total_rows": 2, "rows": [{"line": 2, "client": "MARIA", "code": "47107"}],
                    "clients": ["MARIA"], "errors": [], "repeated_rows": 1},
                    "client_candidates": {"MARIA": [{"id": "c1", "name": "MARIA"}]}}
            self.assertEqual(body["client_resolutions"], {"MARIA": "c1"})
            return {"row_count": 2}
        d = self.dialog("csv", api)
        d.order.setCurrentIndex(1)
        with tempfile.TemporaryDirectory() as tmp:
            d.file = Path(tmp) / "orders.csv"; d.file.write_text("test", encoding="utf-8")
            d.check_file(); self.wait_task(d)
            self.assertFalse(d.send.isEnabled())
            d.resolutions["MARIA"].setCurrentIndex(2)
            self.assertTrue(d.send.isEnabled())
            with patch("manual_import_panel.QMessageBox.information"):
                d.confirm(); self.wait_task(d)
            self.assertFalse(d.send.isEnabled())
            self.assertIn("2 itens", d.status.text())
        self.assertEqual(requests[-1][0], "/orders-manual/o1/import-file")

    def test_errors_block_confirmation(self):
        def api(path, **kwargs):
            if path.startswith("/orders-manual?"):
                return {"items": [], "next_cursor": ""}
            raise AssertionError(path)
        d = self.dialog("csv", api)
        d.show_preview({"preview": {"total_rows": 303, "rows": [], "clients": [], "errors": ["Linha 52: código ausente"], "repeated_rows": 5}})
        self.assertFalse(d.send.isEnabled())
        self.assertIn("Linha 52", d.details.toPlainText())

    def test_unique_size_and_zero_price_are_visible_before_import(self):
        d = self.dialog("csv", lambda path, **kwargs: {"items": [], "next_cursor": ""})
        d.show_preview({"preview": {"total_rows": 1, "rows": [{"line": 2, "client": "MARIA", "code": "47107", "color": "106", "size": "U", "value": "0", "value_cents": 0}], "clients": ["MARIA"], "errors": [], "repeated_rows": 0}})
        self.assertTrue(d.send.isEnabled())
        self.assertEqual(d.table.item(0, 4).text(), "U")
        self.assertEqual(d.table.item(0, 5).text(), "0")
        self.assertIn("tamanho único", d.details.toPlainText())
        self.assertIn("Valor CSV vazio: 0", d.details.toPlainText())
        self.assertIn("Valor planilha", d.details.toPlainText())

    def test_xml_preview_and_context_changes(self):
        d = self.dialog("xml", lambda path, **kwargs: {"items": [], "next_cursor": ""})
        d.show_preview({"invoice": {"key": "123", "header": {"ide": {"nNF": "10"}}, "items": [{"cProd": "1404.47107.P.000106"}], "warnings": []}})
        self.assertTrue(d.send.isEnabled())
        self.assertEqual(d.table.rowCount(), 1)
        d.invalidate_preview()
        self.assertFalse(d.send.isEnabled())

    def test_effective_xml_cost_and_sale_are_shown_beside_original_csv_value(self):
        d = self.dialog("csv", lambda path, **kwargs: {"items": [], "next_cursor": ""})
        d.show_preview({"preview": {"total_rows": 1, "rows": [{"line": 2, "client": "MARIA", "code": "47107",
            "value": "999,00", "cost_price_cents": 8490, "sale_price_cents": 11037, "spread_percent": 30}],
            "clients": ["MARIA"], "errors": [], "repeated_rows": 0}})
        self.assertEqual(d.table.item(0, 5).text(), "999,00")
        self.assertEqual(d.table.item(0, 6).text(), "R$ 84,90")
        self.assertEqual(d.table.item(0, 7).text(), "R$ 110,37")
        self.assertIn("prioridade", d.details.toPlainText())

    def test_xml_preview_shows_fiscal_value_cost_and_calculated_sale(self):
        d = self.dialog("xml", lambda path, **kwargs: {"items": [], "next_cursor": ""})
        d.show_preview({"invoice": {"key": "123", "header": {}, "warnings": [], "items": [{
            "cProd": "1404.47107.P.000106", "vUnCom": "84.9000000000", "cost_price_cents": 8490,
            "sale_price_cents": 11037, "spread_percent": 30}]}})
        self.assertEqual(d.table.item(0, 4).text(), "84.9000000000")
        self.assertEqual(d.table.item(0, 5).text(), "R$ 84,90")
        self.assertEqual(d.table.item(0, 6).text(), "R$ 110,37")


if __name__ == "__main__":
    unittest.main()
