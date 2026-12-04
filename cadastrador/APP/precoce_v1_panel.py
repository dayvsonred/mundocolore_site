"""Guided desktop workspace used only by PRECOCE / V1."""
from pathlib import Path

from PySide6.QtCore import Qt, Signal, QSize
from PySide6.QtGui import QDesktopServices, QIcon
from PySide6.QtCore import QUrl
from PySide6.QtWidgets import (
    QAbstractItemView, QCheckBox, QComboBox, QFrame, QGridLayout, QGroupBox,
    QHBoxLayout, QHeaderView, QLabel, QProgressBar, QPushButton,
    QSpinBox, QTableWidget, QTableWidgetItem, QTextEdit, QVBoxLayout, QWidget,
)


V1_STYLE = """
QWidget#PrecoceV1Brand { background: #f5f6f3; color: #263c36; }
QGroupBox { background: white; border: 1px solid #dce3de; border-radius: 10px;
    margin-top: 16px; padding: 16px 10px 10px; font-weight: 600; }
QGroupBox::title { color: #263c36; left: 12px; padding: 0 6px; }
QLabel#V1Hero { font-size: 24px; font-weight: 700; color: #193e35; }
QLabel#V1Muted { color: #64736d; font-weight: 400; }
QLabel#V1Count { font-size: 25px; font-weight: 700; color: #176b60; }
QLabel#V1ReviewCount { font-size: 25px; font-weight: 700; color: #ad6c20; }
QLabel#V1Status { color: #245c50; background: #edf5f0; border-radius: 6px; padding: 9px; }
QFrame#V1Action { border: 1px solid #e0e6e0; border-radius: 8px; background: #fafbf9; }
QPushButton { background: white; border: 1px solid #cbd9d0; border-radius: 6px;
    color: #28493d; min-height: 30px; padding: 6px 10px; font-weight: 600; }
QPushButton:hover { background: #edf4ef; border-color: #86ad98; }
QPushButton#V1Primary { color: white; background: #176b60; border-color: #176b60; }
QPushButton#V1Primary:hover { background: #11594f; }
QPushButton:disabled { background: #f0f2ef; color: #9aa59e; border-color: #e2e7e1; }
QPushButton#V1Primary:disabled { background: #e8efea; color: #98aaa0; border-color: #e0e7e1; }
QComboBox, QSpinBox { background: #fafbf9; border: 1px solid #d3ded5;
    border-radius: 5px; padding: 5px; min-height: 22px; }
QTableWidget { background: white; alternate-background-color: #f6f8f5;
    border: 1px solid #e1e7e1; gridline-color: #edf0ec; color: #263c36; }
QHeaderView::section { background: #edf2ec; color: #3e5a4b; border: none;
    border-bottom: 1px solid #dbe3d9; padding: 7px; font-weight: 600; }
QProgressBar { border: none; border-radius: 4px; background: #e3ece6; max-height: 6px; }
QProgressBar::chunk { background: #358b72; border-radius: 4px; }
QListWidget { border: 1px solid #e0e7de; border-radius: 6px; background: white; padding: 4px; }
QListWidget::item { padding: 7px; }
QListWidget::item:selected { background: #e0eee4; color: #193e35; border-radius: 4px; }
"""


class PrecoceV1Panel(QWidget):
    choosePdf = Signal()
    pdfIndexChanged = Signal(int)
    modeRequested = Signal(str)

    def __init__(self):
        super().__init__()
        self.source_path = None
        self.session_path = None
        self.excel_path = None
        self.output_dir = None
        self.busy = False
        root = QVBoxLayout(self)
        root.setContentsMargins(0, 0, 0, 0)
        root.setSpacing(10)
        title = QLabel("Prepare os produtos do catálogo")
        title.setObjectName("V1Hero")
        root.addWidget(title)
        root.addWidget(self._note("Escolha o PDF e indique se vai ler os dados ou somente substituir as fotos."))

        source_box = QGroupBox("1. Escolha o PDF")
        source = QVBoxLayout(source_box)
        self.source_mode = QComboBox()
        self.source_mode.addItem("PDF com produtos e preços", "priced")
        self.source_mode.addItem("PDF somente para substituir imagens (pode ser sem preços)", "images_only")
        self.source_mode.currentIndexChanged.connect(self.update_buttons)
        source.addWidget(self.source_mode)
        source_row = QHBoxLayout()
        self.pdf_combo = QComboBox()
        self.pdf_combo.setMinimumContentsLength(18)
        self.pdf_combo.setSizeAdjustPolicy(QComboBox.AdjustToMinimumContentsLengthWithIcon)
        self.pdf_combo.setPlaceholderText("Nenhum PDF selecionado")
        self.pdf_combo.currentIndexChanged.connect(self.pdfIndexChanged.emit)
        self.choose_btn = QPushButton("Selecionar PDF…")
        self.choose_btn.setObjectName("V1Primary")
        self.choose_btn.clicked.connect(self.choosePdf.emit)
        source_row.addWidget(self.pdf_combo, 1)
        source_row.addWidget(self.choose_btn)
        source.addLayout(source_row)
        self.pdf_hint = self._note("Escolha um arquivo do computador. Não é necessário mover o PDF de pasta.")
        source.addWidget(self.pdf_hint)
        pages = QHBoxLayout()
        self.pages_label = QLabel("Nenhum arquivo carregado")
        self.start = QSpinBox()
        self.end = QSpinBox()
        for spin in (self.start, self.end):
            spin.setRange(1, 9999)
            spin.setMaximumWidth(90)
        pages.addWidget(self.pages_label, 1)
        pages.addWidget(QLabel("Ler da página"))
        pages.addWidget(self.start)
        pages.addWidget(QLabel("até"))
        pages.addWidget(self.end)
        source.addLayout(pages)
        self.remove_prices_check = QCheckBox("Este PDF tem preços (R$). Remover os preços das fotos ao enviar ou reenviar.")
        source.addWidget(self.remove_prices_check)
        root.addWidget(source_box)

        actions_box = QGroupBox("2. Escolha a leitura")
        actions = QGridLayout(actions_box)
        self.products_btn = self._action(actions, 0, "Só os produtos", "Leia códigos, tamanhos, descrições e preços. As fotos ficam para depois.", "Ler produtos", "products")
        self.images_btn = self._action(actions, 1, "Só as imagens", "Use os produtos já lidos para recortar e associar as fotos do mesmo PDF.", "Extrair imagens", "images")
        self.both_btn = self._action(actions, 2, "Tudo em uma etapa", "Leia os produtos e prepare suas imagens em uma única execução.", "Ler tudo", "both", primary=True)
        self.images_hint = self._note("Para extrair só as imagens, primeiro use “Ler produtos”.")
        actions.addWidget(self.images_hint, 1, 0, 1, 3)
        root.addWidget(actions_box)

        result_box = QGroupBox("3. Confira o resultado")
        results = QVBoxLayout(result_box)
        metrics = QHBoxLayout()
        self.product_count = self._metric(metrics, "Produtos lidos")
        self.image_count = self._metric(metrics, "Imagens preparadas")
        self.review_count = self._metric(metrics, "Para revisar", warning=True)
        results.addLayout(metrics)
        self.status = QLabel("Selecione uma coleção e um PDF para começar.")
        self.status.setObjectName("V1Status")
        self.status.setWordWrap(True)
        self.status.setTextFormat(Qt.PlainText)
        results.addWidget(self.status)
        self.progress = QProgressBar()
        self.progress.setRange(0, 0)
        self.progress.hide()
        results.addWidget(self.progress)
        self.table = QTableWidget(0, 5)
        self.table.setHorizontalHeaderLabels(["Código", "Descrição", "Tamanho", "Custo", "Fotos"])
        self.table.setEditTriggers(QAbstractItemView.NoEditTriggers)
        self.table.setSelectionBehavior(QAbstractItemView.SelectRows)
        self.table.setAlternatingRowColors(True)
        self.table.setIconSize(QSize(42, 54))
        self.table.cellDoubleClicked.connect(self._open_photo)
        self.table.verticalHeader().hide()
        self.table.horizontalHeader().setSectionResizeMode(QHeaderView.ResizeToContents)
        self.table.horizontalHeader().setSectionResizeMode(1, QHeaderView.Stretch)
        self.table.setMinimumHeight(140)
        self.table.setMaximumHeight(210)
        results.addWidget(self.table)
        result_actions = QHBoxLayout()
        self.excel_btn = QPushButton("Conferir planilha")
        self.excel_btn.clicked.connect(lambda: self._open(self.excel_path))
        self.folder_btn = QPushButton("Abrir pasta dos resultados")
        self.folder_btn.clicked.connect(lambda: self._open(self.output_dir))
        details_btn = QPushButton("Detalhes da leitura")
        self.details = QTextEdit()
        self.details.setReadOnly(True)
        self.details.setMaximumHeight(130)
        self.details.hide()
        details_btn.clicked.connect(lambda: self.details.setVisible(self.details.isHidden()))
        result_actions.addWidget(self.excel_btn)
        result_actions.addWidget(self.folder_btn)
        result_actions.addStretch(1)
        result_actions.addWidget(details_btn)
        results.addLayout(result_actions)
        results.addWidget(self.details)
        root.addWidget(result_box)
        self.update_buttons()

    def _note(self, text):
        label = QLabel(text)
        label.setWordWrap(True)
        label.setObjectName("V1Muted")
        return label

    def _action(self, layout, column, title, explanation, button_label, mode, primary=False):
        frame = QFrame()
        frame.setObjectName("V1Action")
        inner = QVBoxLayout(frame)
        label = QLabel(title)
        label.setStyleSheet("font-weight: 700; font-size: 15px;")
        inner.addWidget(label)
        note = self._note(explanation)
        note.setMinimumHeight(64)
        inner.addWidget(note, 1)
        button = QPushButton(button_label)
        button.help_label = note
        if primary:
            button.setObjectName("V1Primary")
        button.clicked.connect(lambda _checked=False: self.modeRequested.emit(mode))
        inner.addWidget(button)
        layout.addWidget(frame, 0, column)
        layout.setColumnStretch(column, 1)
        return button

    def _metric(self, layout, title, warning=False):
        container = QVBoxLayout()
        count = QLabel("—")
        count.setObjectName("V1ReviewCount" if warning else "V1Count")
        container.addWidget(count)
        container.addWidget(self._note(title))
        layout.addLayout(container, 1)
        return count

    def update_buttons(self):
        ready = self.source_path is not None and self.isEnabled() and not self.busy
        only_images = self.source_mode.currentData() == "images_only"
        self.products_btn.setEnabled(ready and not only_images)
        self.both_btn.setEnabled(ready and not only_images)
        self.images_btn.setEnabled(ready and (only_images or self.session_path is not None))
        self.images_btn.help_label.setText("Localiza o código junto à foto, inclusive no rodapé direito, e busca o produto no site." if only_images else "Use os produtos já lidos para recortar e associar as fotos do mesmo PDF.")
        self.excel_btn.setEnabled(self.excel_path is not None)
        self.folder_btn.setEnabled(self.output_dir is not None)

    def reset_result(self):
        self.session_path = self.excel_path = self.output_dir = None
        for label in (self.product_count, self.image_count, self.review_count):
            label.setText("—")
        self.table.setRowCount(0)
        self.status.setText("Use “Extrair imagens” para buscar os códigos nos produtos já cadastrados." if self.source_path and self.source_mode.currentData() == "images_only" else "PDF selecionado. Use “Ler tudo” ou comece pela leitura dos produtos." if self.source_path else "Selecione uma coleção e um PDF para começar.")
        self.images_hint.setText("Neste modo, só as imagens são preparadas. Os valores e dados do site são mantidos." if self.source_mode.currentData() == "images_only" else "Para extrair só as imagens, primeiro use “Ler produtos”.")
        self.update_buttons()

    def set_busy(self, busy):
        self.busy = busy
        self.choose_btn.setEnabled(not busy)
        self.pdf_combo.setEnabled(not busy)
        self.source_mode.setEnabled(not busy)
        self.start.setEnabled(not busy)
        self.end.setEnabled(not busy)
        self.remove_prices_check.setEnabled(not busy)
        self.progress.setVisible(busy)
        self.update_buttons()

    def show_progress(self, message):
        self.status.setText(message)

    def show_result(self, result):
        self.session_path = result.session_path if result.records else None
        self.excel_path = result.excel_path
        self.output_dir = result.excel_path.parent
        images = sum(len(record.get("imagem", [])) for record in result.records)
        self.product_count.setText(str(len(result.records)))
        self.image_count.setText(str(images))
        self.review_count.setText(str(result.review_count))
        self.table.setRowCount(len(result.records))
        for row, record in enumerate(result.records):
            price = f"R$ {record['preco_custo']:.2f}".replace(".", ",") if record.get("preco_custo") is not None else "—"
            values = [record["codigo"], record["descricao"], record["tamanho_original"], price, str(len(record.get("imagem", [])))]
            for column, value in enumerate(values):
                item = QTableWidgetItem(str(value))
                item.setToolTip(str(value))
                if column == 4 and record.get("imagem"):
                    photo = result.image_dir / record["imagem"][0]
                    if photo.is_file():
                        item.setIcon(QIcon(str(photo)))
                        item.setData(Qt.UserRole, str(photo))
                        item.setToolTip("Clique duas vezes para abrir a foto do produto.")
                self.table.setItem(row, column, item)
            self.table.setRowHeight(row, 62 if record.get("imagem") else 34)
        if not result.records:
            message = "Nenhum produto aprovado nesta leitura. Confira a planilha para revisar os dados."
        elif result.mode == "images_only":
            message = "Imagens preparadas para substituir no site. Os valores e dados existentes serão mantidos."
        elif result.mode == "products":
            message = "Produtos lidos. Você pode conferir a planilha e extrair as imagens quando quiser."
        else:
            message = "Produtos e imagens preparados. Confira os dados e siga para o envio ao site."
        if result.ignored_pages:
            message += f" {len(result.ignored_pages)} página(s) ilustrativa(s) ignorada(s)."
        self.status.setText(message)
        self.images_hint.setText("Imagens associadas aos produtos já cadastrados, sem importar preços deste PDF." if result.mode == "images_only" else "Leitura dos produtos salva. As imagens serão associadas aos mesmos códigos." if self.session_path else "Para extrair só as imagens, primeiro use “Ler produtos”.")
        self.update_buttons()

    def _open(self, path):
        if path and Path(path).exists():
            QDesktopServices.openUrl(QUrl.fromLocalFile(str(Path(path).resolve())))

    def _open_photo(self, row, column):
        if column == 4:
            item = self.table.item(row, column)
            if item:
                self._open(item.data(Qt.UserRole))
