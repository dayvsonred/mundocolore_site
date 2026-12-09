"""Authenticated XML/CSV import UI. Parsing and persistence are authoritative on the API."""
from __future__ import annotations

import base64
import json
import uuid
from pathlib import Path
from typing import Callable

from PySide6.QtCore import QObject, QThread, Signal, Slot
from PySide6.QtWidgets import (
    QCheckBox, QComboBox, QDialog, QFileDialog, QFormLayout, QHBoxLayout,
    QLabel, QLineEdit, QMessageBox, QPushButton, QScrollArea, QTableWidget,
    QTableWidgetItem, QTextEdit, QVBoxLayout, QWidget,
)


class ApiTask(QObject):
    succeeded = Signal(object)
    failed = Signal(str)

    def __init__(self, action: Callable):
        super().__init__()
        self.action = action

    @Slot()
    def run(self):
        try:
            self.succeeded.emit(self.action())
        except Exception as exc:
            self.failed.emit(str(exc))


class ManualImportDialog(QDialog):
    def __init__(self, parent, *, kind: str, request_json: Callable, token: str,
                 brands: list[dict], collections: list[dict], on_expired: Callable):
        super().__init__(parent)
        self.kind = kind
        self.request_json = request_json
        self.token = token
        self.on_expired = on_expired
        self.collections = collections
        self.busy = False
        self.thread = None
        self.worker = None
        self.file: Path | None = None
        self.file_body = None
        self.preview = None
        self.preview_path = ""
        self.resolutions: dict[str, QComboBox] = {}
        self.orders: list[dict] = []
        self.order_cursor = ""
        self.setWindowTitle("Importar DANFE-XML" if kind == "xml" else "Cadastrar pedidos por CSV")
        self.resize(1080, 780)
        layout = QVBoxLayout(self)
        form = QFormLayout()
        self.brand = QComboBox()
        for b in brands:
            self.brand.addItem(b.get("name") or b.get("brand"), b.get("brand_key") or b.get("brand"))
        self.collection = QComboBox()
        self.order = QComboBox()
        self.order.addItem("Criar novo pedido" if kind == "csv" else "Sem vínculo com pedido", "")
        self.name = QLineEdit()
        self.name.setPlaceholderText("Nome do pedido para a coleção selecionada")
        self.create = QPushButton("Criar pedido")
        self.create.clicked.connect(self.create_order)
        name_row = QHBoxLayout(); name_row.addWidget(self.name); name_row.addWidget(self.create)
        form.addRow("Marca", self.brand)
        form.addRow("Ano / coleção", self.collection)
        form.addRow("Pedido", self.order)
        if kind == "csv":
            form.addRow("Novo pedido", name_row)
        self.more_orders = QPushButton("Carregar mais pedidos")
        self.more_orders.clicked.connect(lambda: self.load_orders(more=True))
        form.addRow(self.more_orders)
        layout.addLayout(form)
        self.select = QPushButton("Selecionar XML…" if kind == "xml" else "Selecionar CSV…")
        self.select.clicked.connect(self.select_file)
        self.file_label = QLabel("Nenhum arquivo selecionado")
        self.file_label.setWordWrap(True)
        file_row = QHBoxLayout(); file_row.addWidget(self.select); file_row.addWidget(self.file_label, 1)
        layout.addLayout(file_row)
        self.intentional = QCheckBox("Registrar este CSV novamente como uma nova compra intencional")
        self.intentional.setVisible(kind == "csv")
        self.intentional.toggled.connect(self.invalidate_preview)
        layout.addWidget(self.intentional)
        self.status = QLabel("Selecione a marca, a coleção e o arquivo para conferir.")
        self.status.setWordWrap(True)
        layout.addWidget(self.status)
        self.details = QTextEdit(); self.details.setReadOnly(True); self.details.setMaximumHeight(150)
        layout.addWidget(self.details)
        self.table = QTableWidget()
        self.table.setEditTriggers(QTableWidget.NoEditTriggers)
        layout.addWidget(self.table, 1)
        self.candidate_scroll = QScrollArea(); self.candidate_scroll.setWidgetResizable(True)
        self.candidate_scroll.setMaximumHeight(180)
        self.candidate_widget = QWidget(); self.candidate_form = QFormLayout(self.candidate_widget)
        self.candidate_scroll.setWidget(self.candidate_widget)
        layout.addWidget(self.candidate_scroll)
        actions = QHBoxLayout()
        self.check = QPushButton("Conferir arquivo")
        self.check.clicked.connect(self.check_file)
        self.send = QPushButton("Confirmar importação")
        self.send.setEnabled(False)
        self.send.clicked.connect(self.confirm)
        self.close_button = QPushButton("Fechar"); self.close_button.clicked.connect(self.reject)
        actions.addWidget(self.check); actions.addStretch(); actions.addWidget(self.send); actions.addWidget(self.close_button)
        layout.addLayout(actions)
        self.brand.currentIndexChanged.connect(self.change_brand)
        self.collection.currentIndexChanged.connect(self.change_collection)
        self.order.currentIndexChanged.connect(self.invalidate_preview)
        self.change_brand()

    def api(self, path, method="GET", body=None):
        return self.request_json(path, method=method,
            data=None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8"),
            headers={"Authorization": f"Bearer {self.token}", "Accept": "application/json", "Content-Type": "application/json"})

    def task(self, action, done):
        if self.busy:
            return
        self.busy = True
        self.done_callback = done
        self.outcome = None
        self.set_busy(True)
        self.thread = QThread(self)
        self.worker = ApiTask(action)
        self.worker.moveToThread(self.thread)
        self.thread.started.connect(self.worker.run)
        self.worker.succeeded.connect(self.task_success)
        self.worker.failed.connect(self.task_failure)
        self.worker.succeeded.connect(self.thread.quit)
        self.worker.failed.connect(self.thread.quit)
        self.worker.succeeded.connect(self.worker.deleteLater)
        self.worker.failed.connect(self.worker.deleteLater)
        self.thread.finished.connect(self.task_finished)
        self.thread.start()

    @Slot(object)
    def task_success(self, value):
        self.outcome = (True, value)

    @Slot(str)
    def task_failure(self, error):
        self.outcome = (False, error)

    @Slot()
    def task_finished(self):
        thread = self.thread
        # Join the native thread before releasing its Python worker/callbacks.
        thread.wait()
        self.thread = None; self.worker = None; self.busy = False
        thread.deleteLater()
        self.set_busy(False)
        ok, value = self.outcome or (False, "Operação interrompida; tente novamente.")
        if ok:
            self.done_callback(value)
        else:
            self.status.setText(value)
            if "401" in value:
                self.reject(); self.on_expired()
            else:
                QMessageBox.warning(self, "Importação", value)

    def set_busy(self, value):
        for control in (self.brand, self.collection, self.order, self.name, self.create,
                        self.select, self.check, self.close_button, self.intentional, self.more_orders,
                        self.candidate_scroll):
            control.setEnabled(not value)
        if value:
            self.send.setEnabled(False)
            self.status.setText("Processando…")
        else:
            self.update_ready()

    def change_brand(self):
        self.collection.blockSignals(True); self.collection.clear()
        for c in self.collections:
            if (c.get("brand_key") or c.get("brand")) == self.brand.currentData():
                self.collection.addItem(f"{c.get('year', '')} — {c.get('name', '')}", c.get("collection_key"))
        self.collection.blockSignals(False)
        self.change_collection()

    def change_collection(self):
        self.invalidate_preview()
        self.load_orders()

    def load_orders(self, more=False):
        from urllib.parse import urlencode
        collection = self.collection.currentData()
        if not collection:
            self.order.clear(); self.order.addItem("Sem pedido", ""); self.more_orders.hide(); return
        cursor = self.order_cursor if more else ""
        query = urlencode({"collection_key": collection, "cursor": cursor, "limit": 100})
        def loaded(result):
            previous = self.order.currentData()
            self.orders = (self.orders if more else []) + result.get("items", [])
            self.order.clear(); self.order.addItem("Criar novo pedido" if self.kind == "csv" else "Sem vínculo com pedido", "")
            for order in self.orders:
                self.order.addItem(order["name"], order["id"])
            index = self.order.findData(previous)
            if index >= 0:
                self.order.setCurrentIndex(index)
            self.order_cursor = result.get("next_cursor", "")
            self.more_orders.setVisible(bool(self.order_cursor))
            self.status.setText("Selecione o arquivo e confira os dados antes de importar.")
        self.task(lambda: self.api("/orders-manual?" + query), loaded)

    def create_order(self):
        if not self.name.text().strip() or not self.collection.currentData():
            QMessageBox.warning(self, "Pedido", "Informe o nome do pedido e selecione a coleção."); return
        body = {"name": self.name.text().strip(), "collection_key": self.collection.currentData()}
        def created(order):
            self.orders.append(order); self.order.addItem(order["name"], order["id"])
            self.order.setCurrentIndex(self.order.count()-1)
            self.status.setText("Pedido criado. Selecione o CSV para importar.")
        self.task(lambda: self.api("/orders-manual", "POST", body), created)

    def select_file(self):
        file, _ = QFileDialog.getOpenFileName(self, "Selecionar arquivo", str(Path.home()), "XML (*.xml)" if self.kind == "xml" else "CSV (*.csv)")
        if file:
            self.file = Path(file); self.file_label.setText(str(self.file)); self.invalidate_preview()

    def invalidate_preview(self, *_):
        self.preview = None; self.file_body = None; self.send.setEnabled(False)

    def check_file(self):
        if not self.file or not self.collection.currentData():
            QMessageBox.warning(self, "Importação", "Selecione a coleção e o arquivo."); return
        if self.kind == "csv" and not self.order.currentData():
            QMessageBox.warning(self, "Pedido", "Selecione um pedido existente ou crie um novo."); return
        try:
            if self.file.stat().st_size > 2*1024*1024:
                raise ValueError("O arquivo deve ter no máximo 2 MB.")
            self.file_body = {"filename": self.file.name, "content_base64": base64.b64encode(self.file.read_bytes()).decode("ascii"),
                "collection_key": self.collection.currentData(), "order_id": self.order.currentData(),
                "import_nonce": uuid.uuid4().hex if self.kind == "csv" and self.intentional.isChecked() else ""}
        except (OSError, ValueError) as exc:
            QMessageBox.warning(self, "Arquivo", str(exc)); return
        self.preview_path = "/danfe/import-file" if self.kind == "xml" else f"/orders-manual/{self.order.currentData()}/import-file"
        body = {**self.file_body, "dry_run": True}
        self.task(lambda: self.api(self.preview_path, "POST", body), self.show_preview)

    def show_preview(self, result):
        self.preview = result
        while self.candidate_form.rowCount():
            self.candidate_form.removeRow(0)
        self.resolutions = {}
        if result.get("already_imported"):
            self.status.setText("Arquivo já importado. Nenhum pedido será duplicado.")
            self.table.setRowCount(0); self.details.clear(); self.update_ready(); return
        if self.kind == "csv":
            preview = result.get("preview", {})
            rows = preview.get("rows", [])
            columns = [("line", "Linha"), ("client", "Cliente"), ("code", "Roupa"), ("color", "Cor"),
                       ("size", "Tamanho"), ("value", "Valor CSV"), ("cost_price_cents", "Preço de custo"),
                       ("sale_price_cents", "Valor de venda"), ("spread_percent", "Spread (%)"), ("notes", "Observação")]
            self.status.setText(f"{preview.get('total_rows', len(rows))} linhas · {len(rows)} válidas · {len(preview.get('clients', []))} clientes · {preview.get('repeated_rows', 0)} repetições preservadas")
            defaults = ("Tamanho vazio, nulo ou zero: U (tamanho único). "
                        "Valor CSV vazio: 0; o valor da planilha fica salvo no pedido. "
                        "Custo: vUnCom do DANFE-XML tem prioridade sobre o valor do CSV; sem ambos, 0. "
                        "Venda = base × (1 + spread/100). Em Clientes manuais, marque Valor planilha e salve "
                        "para usar o valor CSV como base, inclusive quando for zero.")
            self.details.setPlainText(defaults + "\n" + ("\n".join(preview.get("errors", [])) or "Novos clientes serão criados como rascunho. Revise os cadastros existentes abaixo."))
            for name, candidates in result.get("client_candidates", {}).items():
                if not candidates:
                    continue
                combo = QComboBox(); combo.addItem("Selecione o cadastro", ""); combo.addItem("Criar outro cliente como rascunho", "new")
                for client in candidates:
                    combo.addItem(f"{client['name']} · {client.get('phone') or 'sem telefone'} · {client.get('neighborhood') or 'sem bairro'} · {client['id'][-6:]}", client["id"])
                combo.currentIndexChanged.connect(self.update_ready)
                self.resolutions[name] = combo; self.candidate_form.addRow(name, combo)
        else:
            invoice = result.get("invoice", {}); rows = invoice.get("items", [])
            columns = [("cProd", "Produto"), ("xProd", "Descrição"), ("cEAN", "EAN"), ("qCom", "Quantidade"),
                       ("vUnCom", "vUnCom (XML)"), ("cost_price_cents", "Preço de custo"),
                       ("sale_price_cents", "Valor de venda"), ("spread_percent", "Spread (%)")]
            self.status.setText(f"Nota {invoice.get('key', '')} · {len(rows)} itens")
            self.details.setPlainText(json.dumps(invoice.get("header", {}), ensure_ascii=False, indent=2) + "\n" + "\n".join(invoice.get("warnings", [])))
        self.table.setColumnCount(len(columns)); self.table.setHorizontalHeaderLabels([label for _, label in columns]); self.table.setRowCount(len(rows))
        for i, row in enumerate(rows):
            for j, (key, _) in enumerate(columns):
                value = row.get(key, "")
                if key in ("cost_price_cents", "sale_price_cents") and value != "":
                    value = f"R$ {int(value) // 100},{int(value) % 100:02d}"
                self.table.setItem(i, j, QTableWidgetItem(str(value)))
        self.table.resizeColumnsToContents(); self.update_ready()

    def update_ready(self, *_):
        self.send.setEnabled(bool(not self.busy and self.preview and not self.preview.get("already_imported")
            and not self.preview.get("preview", {}).get("errors") and all(combo.currentData() for combo in self.resolutions.values())))

    def confirm(self):
        if not self.send.isEnabled() or not self.file_body:
            return
        body = {**self.file_body, "dry_run": False, "client_resolutions": {name: combo.currentData() for name, combo in self.resolutions.items()}}
        def imported(result):
            count = result.get("row_count", result.get("item_count", 0))
            self.invalidate_preview()
            self.status.setText(f"Importação concluída: {count} itens. Consulte os pedidos e clientes no administrador do site.")
            QMessageBox.information(self, "Importação", self.status.text())
        self.task(lambda: self.api(self.preview_path, "POST", body), imported)

    def reject(self):
        if not self.busy:
            super().reject()

    def closeEvent(self, event):
        if self.busy:
            event.ignore()
        else:
            super().closeEvent(event)
