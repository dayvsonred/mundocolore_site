import json
import queue
import secrets
import tkinter as tk
from concurrent.futures import ThreadPoolExecutor
from dataclasses import replace
from datetime import datetime
from pathlib import Path
from tkinter import filedialog, ttk
from uuid import uuid4

import customtkinter as ctk
from PIL import Image

from src.domain.entities.label import Label, ean13_check_digit
from src.domain.exceptions import PrinterError
from src.presentation.components.widgets import BG, BLUE, INK, MUTED, BORDER, GREEN, RED, AMBER, button, card, heading, note
from src.presentation.online_page import OnlinePageMixin


STATUSES = {'': 'Todos os status', 'pending': 'Processando', 'sent_spooler': 'Enviado ao spooler',
            'sent_device': 'Enviado por USB', 'simulated': 'Simulado', 'failed': 'Erro', 'interrupted': 'Interrompido'}
FIELDS = [('first_name', 'Nome da cliente', 10), ('last_name', 'Sobrenome', 10),
          ('neighborhood', 'Bairro', 20), ('purchase_id', 'Identificador da compra', 10),
          ('barcode', 'Código de barras', 13), ('qr_content', 'Conteúdo do QR Code', 500)]


class DashboardApp(OnlinePageMixin, ctk.CTk):
    def __init__(self, controller, renderer, data_dir):
        super().__init__()
        self.controller, self.renderer, self.data_dir = controller, renderer, Path(data_dir)
        self.init_online()
        self.title('Thermal Printer Dashboard')
        self.geometry('1220x940')
        self.minsize(1020, 700)
        ctk.set_appearance_mode('light')
        self.configure(fg_color=BG)
        self.executor = ThreadPoolExecutor(max_workers=1, thread_name_prefix='thermal-worker')
        self.results = queue.Queue()
        self.busy = False
        self.closing = False
        self.debounce = None
        self.image = None
        self.connection_problem = False
        self.current_page = 'Dashboard'
        # The reference UUID is used only for the initial example. New examples use UUID v4.
        self.label = Label(uuid='550e8400-e29b-41d4-a716-446655440000')
        self.variables = {key: tk.StringVar(value=getattr(self.label, key)) for key, _, _ in FIELDS}
        self.barcode_type = tk.StringVar(value=controller.store.setting('barcode_type', 'EAN13'))
        self.mode = tk.StringVar(value=controller.store.setting('print_mode', 'raster'))
        self.zoom = tk.DoubleVar(value=0.75)
        self.fail_next = tk.BooleanVar(value=False)
        self.selected_name = tk.StringVar(value='Simulador · 58 mm')
        self.message = tk.StringVar(value='Buscando impressoras instaladas…')
        self.field_widgets = {}
        self.nav = {}
        self.grid_columnconfigure(1, weight=1)
        self.grid_rowconfigure(0, weight=1)
        self.build_sidebar()
        self.main = ctk.CTkFrame(self, fg_color=BG, corner_radius=0)
        self.main.grid(row=0, column=1, sticky='nsew')
        self.main.grid_columnconfigure(0, weight=1)
        self.main.grid_rowconfigure(1, weight=1)
        header = ctk.CTkFrame(self.main, fg_color='white', corner_radius=0, height=82)
        header.grid(row=0, column=0, sticky='ew')
        header.grid_columnconfigure(0, weight=1)
        self.title_label = heading(header, 'Dashboard', 25)
        self.title_label.grid(row=0, column=0, padx=26, pady=(15, 0), sticky='w')
        note(header, '58-LL Thermal Printer  /  ESC/POS  /  58 mm').grid(row=1, column=0, padx=26, pady=(0, 12), sticky='w')
        self.badge = ctk.CTkLabel(header, text='●  Desconectada', fg_color='#FFF4DB', text_color=AMBER,
                                  corner_radius=14, height=28, font=('Segoe UI', 12, 'bold'))
        self.badge.grid(row=0, column=1, rowspan=2, padx=24, ipadx=13)
        self.content = ctk.CTkScrollableFrame(self.main, fg_color=BG, corner_radius=0)
        self.content.grid(row=1, column=0, sticky='nsew', padx=16, pady=12)
        self.content.grid_columnconfigure(0, weight=1)
        footer = ctk.CTkFrame(self.main, fg_color='white', corner_radius=0)
        footer.grid(row=2, column=0, sticky='ew')
        self.message_widget = ctk.CTkLabel(footer, textvariable=self.message, text_color=MUTED,
                                          font=('Segoe UI', 12), anchor='w', wraplength=850)
        self.message_widget.pack(fill='x', padx=24, pady=10)
        for variable in [*self.variables.values(), self.barcode_type]:
            variable.trace_add('write', self.schedule_preview)
        self.protocol('WM_DELETE_WINDOW', self.close)
        self.show_page('Mundo Colore')
        self.after(100, self.poll)
        self.after(150, self.refresh_devices)
        self.after(350, self.restore_online)

    def build_sidebar(self):
        sidebar = ctk.CTkFrame(self, width=195, fg_color='#111E33', corner_radius=0)
        sidebar.grid(row=0, column=0, sticky='ns')
        sidebar.grid_propagate(False)
        ctk.CTkLabel(sidebar, text='▣  THERMAL', text_color='white', font=('Segoe UI', 21, 'bold')).pack(anchor='w', padx=20, pady=(29, 0))
        ctk.CTkLabel(sidebar, text='PRINTER DASHBOARD', text_color='#91A3BE', font=('Segoe UI', 10)).pack(anchor='w', padx=23, pady=(0, 34))
        for page in ['Mundo Colore', 'Dashboard', 'Impressoras', 'Configuração da etiqueta', 'Histórico de impressões', 'Logs', 'Configurações']:
            widget = ctk.CTkButton(sidebar, text=page, anchor='w', height=43, width=175,
                                   fg_color='transparent', hover_color='#233651', corner_radius=7,
                                   font=('Segoe UI', 12), command=lambda p=page: self.show_page(p))
            widget.pack(padx=10, pady=3)
            self.nav[page] = widget
        ctk.CTkLabel(sidebar, text='ZOSMLVR · 58-LL\n384 dots por linha\nFirmware 58.E-Z10-AA',
                    text_color='#91A3BE', justify='left', font=('Segoe UI', 11)).pack(side='bottom', anchor='w', padx=22, pady=25)

    def notify(self, message, error=False):
        self.message.set(message)
        self.message_widget.configure(text_color=RED if error else MUTED)

    def run_task(self, function, callback=None, connection=False):
        if self.busy:
            self.notify('Aguarde a operação em andamento.')
            return
        self.busy = True
        self.notify('Processando…')
        def work():
            try:
                self.results.put((True, function(), callback, connection))
            except Exception as exc:
                self.results.put((False, exc, callback, connection))
        self.executor.submit(work)

    def poll(self):
        try:
            ok, result, callback, connection = self.results.get_nowait()
        except queue.Empty:
            pass
        else:
            self.busy = False
            if ok:
                if connection:
                    self.connection_problem = False
                if callback:
                    callback(result)
                else:
                    self.notify(str(result))
            else:
                if connection:
                    self.connection_problem = True
                message = str(result) if isinstance(result, (PrinterError, ValueError)) else f'Operação falhou ({type(result).__name__}). Verifique o dispositivo e as configurações.'
                self.notify(message, True)
                if self.current_page == 'Histórico de impressões':
                    self.refresh_history()
            self.update_badge()
            self.update_metrics()
        if self.closing and not self.busy:
            self.executor.submit(self.controller.disconnect)
            self.executor.shutdown(wait=False)
            self.destroy()
            return
        self.after(100, self.poll)

    def show_page(self, page):
        if page != 'Mundo Colore': self.pause_online()
        self.current_page = page
        self.field_widgets = {}
        self.metrics = []
        for child in self.content.winfo_children():
            child.destroy()
        for key, widget in self.nav.items():
            widget.configure(fg_color=BLUE if key == page else 'transparent')
        self.title_label.configure(text=page)
        if page == 'Mundo Colore':
            self.build_online()
        elif page in ('Dashboard', 'Configuração da etiqueta'):
            self.build_editor(page == 'Dashboard')
        elif page == 'Impressoras':
            self.build_printers()
        elif page == 'Histórico de impressões':
            self.build_history()
        elif page == 'Logs':
            self.build_logs()
        else:
            self.build_settings()
        self.update_badge()
        self.after_idle(lambda: self.content._parent_canvas.yview_moveto(0))

    def build_editor(self, with_metrics):
        row = 0
        if with_metrics:
            grid = ctk.CTkFrame(self.content, fg_color='transparent')
            grid.grid(row=row, column=0, sticky='ew', pady=(0, 14))
            for i, title in enumerate(['Impressoras identificadas', 'Impressora conectada', 'Comunicação',
                                       'Solicitações de impressão', 'Solicitações com erro', 'Última solicitação']):
                grid.grid_columnconfigure(i % 3, weight=1, uniform='metric')
                panel = card(grid)
                panel.grid(row=i // 3, column=i % 3, sticky='nsew', padx=4, pady=4)
                note(panel, title).pack(anchor='w', padx=13, pady=(10, 0))
                value = ctk.CTkLabel(panel, text='—', font=('Segoe UI', 15, 'bold'), text_color=INK, anchor='w', wraplength=235)
                value.pack(fill='x', padx=13, pady=(0, 10))
                self.metrics.append(value)
            self.update_metrics()
            row += 1
        panel = card(self.content)
        panel.grid(row=row, column=0, sticky='ew')
        panel.grid_columnconfigure(0, weight=1)
        panel.grid_columnconfigure(1, weight=1)
        editor = ctk.CTkFrame(panel, fg_color='transparent')
        editor.grid(row=0, column=0, sticky='new', padx=22, pady=20)
        editor.grid_columnconfigure(0, weight=1)
        heading(editor, 'Configurar etiqueta').grid(row=0, column=0, sticky='w', pady=(0, 10))
        for i, (key, title, limit) in enumerate(FIELDS):
            label_row = ctk.CTkFrame(editor, fg_color='transparent')
            label_row.grid(row=1 + i * 2, column=0, sticky='ew', pady=(5, 2))
            note(label_row, title).pack(side='left')
            count = note(label_row, '')
            count.pack(side='right')
            entry = ctk.CTkEntry(editor, textvariable=self.variables[key], height=35, fg_color='white', border_color=BORDER,
                                  text_color=INK, font=('Segoe UI', 12))
            entry.grid(row=2 + i * 2, column=0, sticky='ew', pady=(0, 3))
            self.field_widgets[key] = (entry, count)
        note(editor, 'QR vazio utiliza o UUID da etiqueta.').grid(row=13, column=0, sticky='w', pady=(2, 8))
        ctk.CTkOptionMenu(editor, values=['EAN13', 'CODE128'], variable=self.barcode_type, fg_color='#EEF2F8',
                           text_color=INK, button_color='#DCE4F0').grid(row=14, column=0, sticky='ew')
        self.validation_widget = ctk.CTkLabel(editor, text='', text_color=RED, wraplength=340, justify='left', anchor='w', font=('Segoe UI', 11))
        self.validation_widget.grid(row=15, column=0, sticky='ew', pady=(4, 0))
        button(editor, 'Imprimir etiqueta personalizada', self.print_current, True).grid(row=16, column=0, sticky='ew', pady=(9, 5))
        actions = [('Imprimir etiqueta de teste', self.print_test), ('Gerar dados de teste', self.generate_data),
                   ('Atualizar pré-visualização', self.refresh_preview), ('Limpar formulário', self.clear_form)]
        for i, (title, command) in enumerate(actions):
            button(editor, title, command).grid(row=17 + i, column=0, sticky='ew', pady=3)
        self.metadata = note(editor, '', justify='left', wraplength=350)
        self.metadata.grid(row=21, column=0, sticky='w', pady=(10, 0))
        preview = ctk.CTkFrame(panel, fg_color='#F8FAFD', corner_radius=9)
        preview.grid(row=0, column=1, sticky='nsew', padx=(0, 16), pady=16)
        heading(preview, 'Pré-visualização', 16).pack(anchor='w', padx=18, pady=(12, 3))
        note(preview, 'Papel 58 mm · 384 dots').pack(anchor='w', padx=18)
        self.preview_widget = ctk.CTkLabel(preview, text='', fg_color='white', corner_radius=0)
        self.preview_widget.pack(padx=14, pady=12)
        controls = ctk.CTkFrame(preview, fg_color='transparent')
        controls.pack(fill='x', padx=18)
        note(controls, 'Zoom').pack(side='left')
        ctk.CTkSlider(controls, from_=0.45, to=1.0, variable=self.zoom, number_of_steps=11,
                       command=lambda _: self.display_preview(), width=160).pack(side='right', padx=4)
        button(preview, 'Exportar PNG', self.export_png).pack(fill='x', padx=18, pady=(12, 18))
        self.refresh_preview()

    def update_metrics(self):
        if not getattr(self, 'metrics', None):
            return
        stats = self.controller.store.stats()
        connected = self.controller.selected
        last = datetime.fromisoformat(stats['last']).strftime('%d/%m/%Y %H:%M') if stats['last'] else 'Nenhuma'
        values = [str(len(self.controller.printers)), connected.name if connected else 'Nenhuma',
                  'Erro de comunicação' if self.connection_problem else ('Simulação' if connected and connected.transport == 'mock' else 'Fila acessível' if connected else 'Desconectada'),
                  str(stats['total']), str(stats['errors']), last]
        for widget, value in zip(self.metrics, values):
            widget.configure(text=value)

    def snapshot(self):
        return replace(self.label, **{key: var.get() for key, var in self.variables.items()}, barcode_type=self.barcode_type.get())

    def schedule_preview(self, *_):
        if self.debounce:
            self.after_cancel(self.debounce)
        self.debounce = self.after(180, self.refresh_preview)

    def refresh_preview(self):
        self.debounce = None
        label = self.snapshot()
        errors = label.errors()
        for key, (entry, counter) in self.field_widgets.items():
            value = self.variables[key].get()
            limit = next(item[2] for item in FIELDS if item[0] == key)
            if key == 'barcode' and label.barcode_type == 'CODE128':
                limit = 20
            count = len(value.encode('utf-8')) if key == 'qr_content' else len(value)
            counter.configure(text=f'{count}/{limit}' + (' bytes' if key == 'qr_content' else ''), text_color=RED if key in errors else MUTED)
            entry.configure(border_color=RED if key in errors else BORDER)
        if self.current_page not in ('Dashboard', 'Configuração da etiqueta'):
            return
        if errors:
            self.validation_widget.configure(text=next(iter(errors.values())))
            self.image = None
            self.preview_widget.configure(image=None, text='Preencha os campos válidos\npara visualizar a etiqueta.', height=400, text_color=MUTED)
            return
        try:
            self.image = self.renderer.render(label)
        except ValueError as exc:
            self.image = None
            self.validation_widget.configure(text=str(exc))
            self.preview_widget.configure(image=None, text='Pré-visualização indisponível', height=400)
            return
        self.validation_widget.configure(text='')
        self.metadata.configure(text=f'{label.display_date}\nUUID: {label.uuid}')
        self.display_preview()

    def display_preview(self):
        if self.image is None or self.current_page not in ('Dashboard', 'Configuração da etiqueta'):
            return
        size = (int(self.image.width * self.zoom.get()), int(self.image.height * self.zoom.get()))
        # Use nearest-neighbor scaling so the preview keeps hard barcode edges.
        scaled = self.image.convert('RGB').resize(size, Image.Resampling.NEAREST)
        self.preview_image = ctk.CTkImage(light_image=scaled, dark_image=scaled, size=size)
        self.preview_widget.configure(image=self.preview_image, text='', width=size[0], height=size[1])

    def set_label(self, label):
        self.label = label
        self.barcode_type.set(label.barcode_type)
        for key, value in self.variables.items():
            value.set(getattr(label, key))
        self.refresh_preview()

    def generate_data(self):
        digits = ''.join(secrets.choice('0123456789') for _ in range(12))
        self.set_label(Label(first_name=secrets.choice(['MARIA CLAR', 'ANA PAULA', 'JÚLIA']),
                             last_name=secrets.choice(['SOUZA LIMA', 'SILVA', 'OLIVEIRA']),
                             neighborhood=secrets.choice(['BELA VISTA NORTE', 'CENTRO', 'JARDIM DAS FLORES']),
                             purchase_id=''.join(secrets.choice('ABCDEFGHJKLMNPQRSTUVWXYZ0123456789#') for _ in range(10)),
                             barcode=digits + ean13_check_digit(digits), barcode_type=self.barcode_type.get()))
        self.notify('Novos dados de teste gerados, com data atual e UUID v4.')

    def clear_form(self):
        self.set_label(Label(first_name='', last_name='', neighborhood='', purchase_id='', barcode=''))

    def print_current(self):
        try:
            label = replace(self.snapshot(), created_at=datetime.now().astimezone().isoformat(timespec='seconds'))
            label.validate()
            if self.busy:
                self.notify('Aguarde a operação em andamento.')
                return
            if not self.controller.transport:
                raise PrinterError('Abra Impressoras e conecte o equipamento ou simulador.')
            self.set_label(label)
            mode = self.mode.get()
            fail = self.fail_next.get()
            self.fail_next.set(False)
            self.run_task(lambda: self.controller.print(label, mode, fail), self.print_finished, connection=True)
        except ValueError as exc:
            self.notify(str(exc), True)
        except PrinterError as exc:
            self.notify(str(exc), True)

    def print_test(self):
        self.set_label(Label())
        self.print_current()

    def print_finished(self, receipt):
        self.notify(receipt.message)
        if self.current_page == 'Histórico de impressões':
            self.refresh_history()

    def export_png(self):
        try:
            label = self.snapshot()
            image = self.renderer.render(label)
        except ValueError as exc:
            self.notify(str(exc), True)
            return
        path = filedialog.asksaveasfilename(parent=self, title='Exportar etiqueta', defaultextension='.png',
                                           filetypes=[('Imagem PNG', '*.png')], initialfile=f'etiqueta-{label.uuid}.png')
        if path:
            self.run_task(lambda: self.save_png(image, path))

    @staticmethod
    def save_png(image, path):
        image.save(path, format='PNG')
        return f'PNG exportado em 384 dots: {path}'

    def update_badge(self):
        selected = self.controller.selected
        if self.connection_problem:
            text, fg, color = '●  Erro de comunicação', '#FDE9EB', RED
        elif selected and selected.transport == 'mock':
            text, fg, color = '●  Modo de simulação', '#FFF4DB', AMBER
        elif selected:
            text, fg, color = '●  Canal disponível', '#DEF4E8', GREEN
        else:
            text, fg, color = '●  Desconectada', '#FFF4DB', AMBER
        self.badge.configure(text=text, fg_color=fg, text_color=color)

    def refresh_devices(self):
        self.run_task(self.controller.discover, self.devices_found)

    def devices_found(self, result):
        printers, warnings = result
        default = self.controller.store.setting('default_printer', 'mock')
        selected = next((p for p in printers if p.id == default), printers[0])
        if self.controller.selected:
            selected = self.controller.selected
        self.selected_name.set(selected.name)
        self.notify(f'{len(printers)} opções encontradas.' + (' ' + ' '.join(warnings) if warnings else ''))
        if self.current_page == 'Impressoras':
            self.show_page('Impressoras')

    def build_printers(self):
        panel = card(self.content)
        panel.grid(row=0, column=0, sticky='ew', padx=4, pady=4)
        heading(panel, 'Dispositivos e filas de impressão').pack(anchor='w', padx=22, pady=(18, 3))
        note(panel, 'Prioridade: driver Windows + RAW. Selecione uma fila ESC/POS de 58 mm.', wraplength=760).pack(anchor='w', padx=22, pady=(0, 14))
        names = [p.name for p in self.controller.printers] or ['Simulador · 58 mm']
        ctk.CTkOptionMenu(panel, variable=self.selected_name, values=names, command=lambda _: self.printer_details(),
                          fg_color='#EEF2F8', text_color=INK, button_color=BLUE, height=38).pack(fill='x', padx=22)
        self.details = ctk.CTkTextbox(panel, height=210, fg_color='#F5F7FB', text_color=INK, font=('Consolas', 13))
        self.details.pack(fill='x', padx=22, pady=14)
        self.printer_details()
        controls = ctk.CTkFrame(panel, fg_color='transparent')
        controls.pack(fill='x', padx=18, pady=6)
        for i, (title, action) in enumerate([('Buscar impressoras', self.refresh_devices), ('Conectar', self.connect_selected),
                                           ('Desconectar', self.disconnect_selected), ('Testar comunicação', self.test_connection)]):
            controls.grid_columnconfigure(i % 2, weight=1)
            button(controls, title, action, title == 'Conectar').grid(row=i // 2, column=i % 2, sticky='ew', padx=4, pady=4)
        button(panel, 'Salvar seleção como padrão do aplicativo', self.save_default).pack(fill='x', padx=22, pady=12)
        note(panel, 'O teste verifica o canal de comunicação e não imprime. O spooler pode aceitar trabalhos mesmo sem resposta física.\nUSB direto depende de libusb e driver compatível; não substituímos o driver Windows automaticamente.',
             wraplength=740, justify='left').pack(anchor='w', padx=22, pady=(0, 22))
        inventory = card(self.content)
        inventory.grid(row=1, column=0, sticky='ew', padx=4, pady=14)
        heading(inventory, 'Dispositivos USB identificados no Windows', 16).pack(anchor='w', padx=22, pady=(16, 4))
        note(inventory, 'Inventário PnP somente leitura. Estes IDs não são associados automaticamente às filas.', wraplength=740).pack(anchor='w', padx=22)
        usb_text = ctk.CTkTextbox(inventory, height=180, fg_color='#F5F7FB', text_color=INK, font=('Consolas', 12))
        usb_text.pack(fill='x', padx=22, pady=16)
        rows = [f"{'[Impressão USB] ' if d['printer_class'] else ''}{d['name']}  ·  VID {d['vendor_id']:04X} / PID {d['product_id']:04X}" for d in self.controller.usb_devices]
        usb_text.insert('1.0', '\n'.join(rows) or 'Nenhum dispositivo USB identificado.')
        usb_text.configure(state='disabled')

    def selected_info(self):
        return next((p for p in self.controller.printers if p.name == self.selected_name.get()), None)

    def printer_details(self):
        info = self.selected_info()
        if not info:
            text = 'Clique em Buscar impressoras para atualizar a lista.'
        else:
            ids = f'{info.vendor_id:04X}:{info.product_id:04X}' if info.vendor_id is not None and info.product_id is not None else 'Não informado pelo driver'
            text = f'Nome: {info.name}\nTransporte: {info.transport}\nPorta: {info.port}\nDriver: {info.driver or "—"}\nVID:PID: {ids}\nStatus da fila: {info.status}\nInterface: {info.interface if info.interface is not None else "—"}   Endpoint OUT: {hex(info.endpoint) if info.endpoint is not None else "—"}'
        self.details.configure(state='normal')
        self.details.delete('1.0', 'end')
        self.details.insert('1.0', text)
        self.details.configure(state='disabled')

    def connect_selected(self):
        info = self.selected_info()
        if info:
            self.run_task(lambda: self.controller.connect(info), connection=True)
        else:
            self.notify('Busque e selecione uma impressora.', True)

    def disconnect_selected(self):
        self.run_task(self.controller.disconnect, connection=True)

    def test_connection(self):
        self.run_task(self.controller.test, connection=True)

    def save_default(self):
        info = self.selected_info()
        if info:
            self.controller.store.save_setting('default_printer', info.id)
            self.notify('Seleção salva como padrão do aplicativo. A conexão é manual.')

    def build_history(self):
        panel = card(self.content)
        panel.grid(row=0, column=0, sticky='ew', padx=4)
        heading(panel, 'Solicitações e reimpressão').pack(anchor='w', padx=20, pady=(18, 6))
        note(panel, 'Reimprimir mantém o UUID e a data da etiqueta original e cria uma nova solicitação.').pack(anchor='w', padx=20)
        filters = ctk.CTkFrame(panel, fg_color='transparent')
        filters.pack(fill='x', padx=20, pady=15)
        self.history_query = tk.StringVar()
        self.history_status = tk.StringVar(value='Todos os status')
        ctk.CTkEntry(filters, textvariable=self.history_query, placeholder_text='UUID, data ISO ou impressora', width=260).pack(side='left', padx=(0, 8))
        ctk.CTkOptionMenu(filters, variable=self.history_status, values=list(STATUSES.values()), width=180).pack(side='left')
        button(filters, 'Filtrar', self.refresh_history, width=80).pack(side='right')
        style = ttk.Style()
        style.theme_use('clam')
        style.configure('Treeview', rowheight=33, font=('Segoe UI', 10), background='white', fieldbackground='white', foreground=INK)
        style.configure('Treeview.Heading', font=('Segoe UI', 10, 'bold'), background='#EEF2F8')
        table_frame = ctk.CTkFrame(panel, fg_color='transparent')
        table_frame.pack(fill='both', expand=True, padx=20)
        columns = ('date', 'uuid', 'printer', 'status')
        self.history_table = ttk.Treeview(table_frame, columns=columns, show='headings', height=12, selectmode='browse')
        for key, title, width in [('date', 'Solicitação', 140), ('uuid', 'UUID da etiqueta', 250),
                                  ('printer', 'Impressora', 155), ('status', 'Status', 160)]:
            self.history_table.heading(key, text=title)
            self.history_table.column(key, width=width, minwidth=95, stretch=True)
        self.history_table.grid(row=0, column=0, sticky='nsew')
        scrollbar = ttk.Scrollbar(table_frame, orient='horizontal', command=self.history_table.xview)
        scrollbar.grid(row=1, column=0, sticky='ew')
        self.history_table.configure(xscrollcommand=scrollbar.set)
        vertical = ttk.Scrollbar(table_frame, command=self.history_table.yview)
        vertical.grid(row=0, column=1, sticky='ns')
        self.history_table.configure(yscrollcommand=vertical.set)
        table_frame.grid_columnconfigure(0, weight=1)
        self.history_detail = note(panel, 'Selecione uma solicitação para ver os detalhes.', wraplength=760, justify='left')
        self.history_detail.pack(anchor='w', padx=20, pady=12)
        self.history_table.bind('<<TreeviewSelect>>', self.history_selected)
        button(panel, 'Reimprimir seleção na impressora conectada', self.reprint).pack(fill='x', padx=20, pady=(0, 20))
        self.refresh_history()

    def refresh_history(self):
        status = next(key for key, title in STATUSES.items() if title == self.history_status.get())
        rows = self.controller.store.history(status, self.history_query.get())
        self.history_rows = {row['id']: row for row in rows}
        for item in self.history_table.get_children():
            self.history_table.delete(item)
        for row in rows:
            self.history_table.insert('', 'end', iid=row['id'], values=(datetime.fromisoformat(row['requested_at']).strftime('%d/%m/%Y %H:%M'),
                                      row['label_uuid'], row['printer'], STATUSES.get(row['status'], row['status'])))
        self.history_detail.configure(text=f'{len(rows)} solicitações exibidas (até 500).')

    def history_selected(self, _=None):
        selection = self.history_table.selection()
        if selection:
            row = self.history_rows[selection[0]]
            self.history_detail.configure(text=f"{row['message']}\nModo: {row['mode']} · Job spooler: {row['spooler_id'] or '—'}\nPNG: {row['artifact'] or '—'}")

    def reprint(self):
        selection = self.history_table.selection()
        if not selection:
            self.notify('Selecione uma solicitação no histórico.', True)
            return
        label = self.controller.store.label_for_job(selection[0])
        if getattr(label, 'is_online', False):
            if not self.cloud.token:
                self.show_page('Mundo Colore');self.notify('Entre no Mundo Colore para registrar a reimpressão.', True);return
            vid=label.data.get('verification_record_id')
            if not vid:
                self.notify('Faça uma nova busca para registrar esta impressão.',True);return
            item=label.data.get('item_id','') if label.data['kind']=='label' else ''
            from src.application.services.online_printing import PRESENTATION_FIELDS
            presentation={key:label.data[key] for key in PRESENTATION_FIELDS}
            self.run_task(lambda:self.online.print(vid,reprint_item=item,presentation=presentation),lambda result:self.notify(result['message']))
            return
        if not self.controller.transport:
            self.notify('Conecte a impressora que receberá a reimpressão.', True)
            return
        mode = self.mode.get()
        self.run_task(lambda: self.controller.print(label, mode), self.print_finished, connection=True)

    def build_logs(self):
        panel = card(self.content)
        panel.grid(row=0, column=0, sticky='ew')
        heading(panel, 'Logs de processamento').pack(anchor='w', padx=20, pady=(18, 4))
        note(panel, 'Somente ID da solicitação, status e tipo de erro. Os campos da etiqueta não entram nos logs.').pack(anchor='w', padx=20)
        text = ctk.CTkTextbox(panel, height=460, fg_color='#111E33', text_color='#D5E2F5', font=('Consolas', 12), wrap='word')
        text.pack(fill='both', expand=True, padx=20, pady=20)
        path = self.data_dir / 'dashboard.log'
        text.insert('1.0', path.read_text(encoding='utf-8')[-100000:] if path.exists() else 'Nenhum evento registrado.')
        text.configure(state='disabled')
        button(panel, 'Atualizar logs', lambda: self.show_page('Logs')).pack(anchor='w', padx=20, pady=(0, 20))

    def build_settings(self):
        panel = card(self.content)
        panel.grid(row=0, column=0, sticky='ew')
        heading(panel, 'Preferências de impressão').pack(anchor='w', padx=22, pady=(20, 12))
        note(panel, 'Modo raster: mesma imagem da prévia. Recomendado para a primeira impressão.').pack(anchor='w', padx=22)
        note(panel, 'Modo nativo: texto, barras e QR em ESC/POS; separadores em raster. A aparência varia pelo firmware.',
             wraplength=750).pack(anchor='w', padx=22, pady=(0, 10))
        ctk.CTkSegmentedButton(panel, values=['raster', 'native'], variable=self.mode).pack(anchor='w', padx=22, pady=8)
        button(panel, 'Salvar preferências', self.save_preferences, True).pack(anchor='w', padx=22, pady=12)
        heading(panel, 'Simulação', 16).pack(anchor='w', padx=22, pady=(18, 5))
        ctk.CTkCheckBox(panel, text='Simular falha na próxima impressão pelo MockPrinter', variable=self.fail_next,
                         text_color=INK).pack(anchor='w', padx=22, pady=12)
        note(panel, f'Dados locais: {self.data_dir}\nPrévia/exportação: 384 pixels · papel 58 mm · WPC1252\nCorte automático desativado. API REST reservada para etapa futura.',
             wraplength=730, justify='left').pack(anchor='w', padx=22, pady=(12, 24))

    def save_preferences(self):
        self.controller.store.save_setting('print_mode', self.mode.get())
        self.controller.store.save_setting('barcode_type', self.barcode_type.get())
        self.notify('Preferências salvas.')

    def close(self):
        self.pause_online()
        self.closing = True
        self.notify('Finalizando a operação em andamento antes de fechar…' if self.busy else 'Fechando…')
